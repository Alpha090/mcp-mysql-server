package tunnel

import (
	"context"
	"fmt"
	"mcp-mysql-server/config"
	"mcp-mysql-server/errors"
	"mcp-mysql-server/logger"
	"net"
	"os"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/agent"
)

// Manager handles SSH tunnel lifecycle.
type Manager struct {
	client *ssh.Client
	cfg    *config.Config
	log    *logger.Logger
}

// NewManager creates a new SSH tunnel manager.
func NewManager(cfg *config.Config, log *logger.Logger) *Manager {
	return &Manager{
		cfg: cfg,
		log: log,
	}
}

// Connect establishes an SSH connection to the remote host.
func (m *Manager) Connect(ctx context.Context) error {
	sshConfig, err := m.buildSSHConfig()
	if err != nil {
		m.log.Error("Failed to build SSH config: %v", err)
		return errors.ErrSSHConnectionFailed
	}

	addr := fmt.Sprintf("%s:%d", m.cfg.SSH.Host, m.cfg.SSH.Port)
	client, err := ssh.Dial("tcp", addr, sshConfig)
	if err != nil {
		m.log.Error("Failed to dial SSH server: %v", err)
		m.log.Error("Troubleshooting: Verify SSH connection manually with: ssh %s@%s -p %d",
			m.cfg.SSH.User, m.cfg.SSH.Host, m.cfg.SSH.Port)
		m.log.Error("Ensure your public key is in the server's ~/.ssh/authorized_keys file")
		return errors.ErrSSHConnectionFailed
	}

	m.client = client
	m.log.Info("SSH tunnel established to %s", addr)
	return nil
}

// Client returns the SSH client.
func (m *Manager) Client() *ssh.Client {
	return m.client
}

// Close closes the SSH connection.
func (m *Manager) Close() error {
	if m.client != nil {
		return m.client.Close()
	}
	return nil
}

// buildSSHConfig creates SSH client configuration.
func (m *Manager) buildSSHConfig() (*ssh.ClientConfig, error) {
	authMethods := []ssh.AuthMethod{}
	var authErrors []string

	// Try SSH agent first
	if m.cfg.SSH.AuthSock != "" {
		agentClient, err := m.getSSHAgent()
		if err == nil && agentClient != nil {
			signers, err := agentClient.Signers()
			if err == nil && len(signers) > 0 {
				authMethods = append(authMethods, ssh.PublicKeysCallback(agentClient.Signers))
				m.log.Info("SSH agent authentication configured with %d key(s)", len(signers))
			} else {
				authErrors = append(authErrors, fmt.Sprintf("SSH agent has no keys: %v", err))
				m.log.Warn("SSH agent has no keys available: %v", err)
			}
		} else {
			authErrors = append(authErrors, fmt.Sprintf("SSH agent failed: %v", err))
			m.log.Warn("SSH agent authentication failed: %v", err)
		}
	}

	// Try SSH key file
	if m.cfg.SSH.KeyPath != "" {
		signer, err := m.loadPrivateKey()
		if err == nil {
			// Get the public key for logging
			pubKey := signer.PublicKey()
			if pubKey != nil {
				m.log.Info("SSH key file authentication configured from %s (type: %s)", m.cfg.SSH.KeyPath, pubKey.Type())
			} else {
				m.log.Info("SSH key file authentication configured from %s", m.cfg.SSH.KeyPath)
			}
			authMethods = append(authMethods, ssh.PublicKeys(signer))
		} else {
			authErrors = append(authErrors, fmt.Sprintf("SSH key file failed: %v", err))
			m.log.Warn("SSH key file authentication failed (%s): %v", m.cfg.SSH.KeyPath, err)
		}
	}

	if len(authMethods) == 0 {
		errorMsg := "no SSH authentication method available"
		if len(authErrors) > 0 {
			errorMsg += fmt.Sprintf(" (attempted: %v)", authErrors)
		}
		return nil, fmt.Errorf(errorMsg)
	}

	m.log.Info("Attempting SSH connection to %s@%s:%d with %d authentication method(s)",
		m.cfg.SSH.User, m.cfg.SSH.Host, m.cfg.SSH.Port, len(authMethods))

	return &ssh.ClientConfig{
		User:            m.cfg.SSH.User,
		Auth:            authMethods,
		HostKeyCallback: ssh.InsecureIgnoreHostKey(), // In production, use proper host key verification
	}, nil
}

// getSSHAgent connects to the SSH agent.
func (m *Manager) getSSHAgent() (agent.Agent, error) {
	if m.cfg.SSH.AuthSock == "" {
		return nil, fmt.Errorf("SSH_AUTH_SOCK not set")
	}

	conn, err := net.Dial("unix", m.cfg.SSH.AuthSock)
	if err != nil {
		return nil, fmt.Errorf("failed to connect to SSH agent at %s: %w", m.cfg.SSH.AuthSock, err)
	}

	agentClient := agent.NewClient(conn)
	if agentClient == nil {
		conn.Close()
		return nil, fmt.Errorf("failed to create SSH agent client")
	}

	return agentClient, nil
}

// loadPrivateKey loads an SSH private key from file.
func (m *Manager) loadPrivateKey() (ssh.Signer, error) {
	// Check if file exists
	if _, err := os.Stat(m.cfg.SSH.KeyPath); os.IsNotExist(err) {
		return nil, fmt.Errorf("key file does not exist: %s", m.cfg.SSH.KeyPath)
	}

	keyBytes, err := os.ReadFile(m.cfg.SSH.KeyPath)
	if err != nil {
		return nil, fmt.Errorf("failed to read key file: %w", err)
	}

	// Try parsing without passphrase first
	signer, err := ssh.ParsePrivateKey(keyBytes)
	if err != nil {
		// If it's a passphrase-protected key, provide a helpful error
		if err.Error() == "ssh: this private key is passphrase protected" {
			return nil, fmt.Errorf("key file is encrypted with a passphrase (not supported yet): %s", m.cfg.SSH.KeyPath)
		}
		return nil, fmt.Errorf("failed to parse private key: %w", err)
	}

	return signer, nil
}
