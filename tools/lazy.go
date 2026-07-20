package tools

import (
	"context"
	"database/sql"
	"fmt"
	"mcp-mysql-server/config"
	"mcp-mysql-server/credentials"
	"mcp-mysql-server/errors"
	"mcp-mysql-server/logger"
	"mcp-mysql-server/tunnel"
	"net"
	"strings"
	"sync"

	"github.com/go-sql-driver/mysql"
	"golang.org/x/crypto/ssh"
)

// ConnectionInfo describes a named connection for listing.
type ConnectionInfo struct {
	Name        string
	Host        string
	Description string
	Credential  string
	Active      bool
}

type connectionState struct {
	host       string
	credential string
	tunnelMgr  *tunnel.Manager
	inner      *QueryTool
}

// LazyQueryTool manages multiple named MySQL connections with lazy initialization.
type LazyQueryTool struct {
	cfg         *config.Config
	creds       *credentials.Store
	log         *logger.Logger
	mu          sync.Mutex
	activeConn  string
	connections map[string]*connectionState
}

// NewLazyQueryTool creates a new lazy query tool. No connection is active by default.
func NewLazyQueryTool(cfg *config.Config, creds *credentials.Store, log *logger.Logger) *LazyQueryTool {
	conns := make(map[string]*connectionState, len(cfg.Connections))
	for _, c := range cfg.Connections {
		conns[c.Name] = &connectionState{host: c.Host, credential: c.Credential}
	}

	return &LazyQueryTool{
		cfg:         cfg,
		creds:       creds,
		log:         log,
		activeConn:  "",
		connections: conns,
	}
}

// RunQuery runs a query against the given connection. If connName is empty it
// reuses the last-used connection, or the only connection if exactly one exists.
// Connections are established lazily and retried once on connection failure.
func (l *LazyQueryTool) RunQuery(ctx context.Context, query, connName string) (interface{}, error) {
	if err := l.selectConnection(connName); err != nil {
		return nil, err
	}

	if err := l.ensureConnected(ctx); err != nil {
		return nil, err
	}

	state := l.connections[l.activeConn]
	result, err := state.inner.RunQuery(ctx, query)
	if err == nil {
		return result, nil
	}

	if !isConnectionError(err) {
		return nil, err
	}

	l.log.Info("Connection error detected, reconnecting %s", l.activeConn)
	l.closeConnection(l.activeConn)

	if err := l.ensureConnected(ctx); err != nil {
		return nil, err
	}

	state = l.connections[l.activeConn]
	return state.inner.RunQuery(ctx, query)
}

// TestConnection verifies connectivity for the given connection without running
// a user query: it establishes the SSH tunnel and DB connection if needed,
// performs a round-trip, and reports the MySQL server version. Like RunQuery,
// an empty connName reuses the last-used connection (or the sole one). The
// returned error distinguishes an SSH tunnel failure from a database failure.
func (l *LazyQueryTool) TestConnection(ctx context.Context, connName string) (interface{}, error) {
	if err := l.selectConnection(connName); err != nil {
		return nil, err
	}

	if err := l.ensureConnected(ctx); err != nil {
		return nil, err
	}

	version, err := l.pingActive(ctx)
	if err != nil && isConnectionError(err) {
		l.log.Info("Connection error during test, reconnecting %s", l.activeConn)
		l.closeConnection(l.activeConn)
		if err := l.ensureConnected(ctx); err != nil {
			return nil, err
		}
		version, err = l.pingActive(ctx)
	}
	if err != nil {
		l.log.Error("Connection test round-trip failed: %v", err)
		return nil, errors.ErrDBConnectionFailed
	}

	l.mu.Lock()
	name := l.activeConn
	host := l.connections[name].host
	l.mu.Unlock()

	return map[string]interface{}{
		"ok":             true,
		"connection":     name,
		"host":           host,
		"ssh_host":       l.cfg.SSH.Host,
		"database":       l.cfg.DB.Database,
		"server_version": version,
	}, nil
}

// pingActive runs a lightweight round-trip against the active connection and
// returns the reported MySQL server version.
func (l *LazyQueryTool) pingActive(ctx context.Context) (string, error) {
	l.mu.Lock()
	state := l.connections[l.activeConn]
	l.mu.Unlock()
	if state == nil || state.inner == nil {
		return "", errors.ErrDBConnectionFailed
	}

	pingCtx, cancel := context.WithTimeout(ctx, l.cfg.Sec.MaxQueryTime)
	defer cancel()

	var version string
	if err := state.inner.db.QueryRowContext(pingCtx, "SELECT VERSION()").Scan(&version); err != nil {
		return "", err
	}
	return version, nil
}

// selectConnection resolves which connection a query should target and marks it
// active. An explicit name always wins; otherwise the last-used connection is
// reused, falling back to the sole connection when only one is configured.
func (l *LazyQueryTool) selectConnection(connName string) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	if connName == "" {
		if l.activeConn != "" {
			return nil
		}
		if len(l.connections) == 1 {
			for n := range l.connections {
				l.activeConn = n
			}
			return nil
		}
		return errors.ErrNoActiveConnection
	}

	if _, exists := l.connections[connName]; !exists {
		return errors.ErrConnectionNotFound
	}
	l.activeConn = connName
	return nil
}

// AddConnection adds a new connection and persists to disk. An empty credential
// means the connection uses the "default" credential set.
func (l *LazyQueryTool) AddConnection(name, host, description, credential string) (string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	if _, exists := l.connections[name]; exists {
		return "", fmt.Errorf("connection '%s' already exists", name)
	}
	if credential != "" && !l.creds.Has(credential) {
		return "", errors.ErrCredentialNotFound
	}

	l.connections[name] = &connectionState{host: host, credential: credential}
	l.cfg.Connections = append(l.cfg.Connections, config.ConnectionEntry{Name: name, Host: host, Description: description, Credential: credential})

	if err := config.SaveConnections(l.cfg.ConnectionsFile, l.cfg.Connections); err != nil {
		return "", fmt.Errorf("failed to save: %v", err)
	}

	msg := fmt.Sprintf("Added connection '%s' (host: %s", name, host)
	if description != "" {
		msg += fmt.Sprintf(", description: %s", description)
	}
	if credential != "" {
		msg += fmt.Sprintf(", credential: %s", credential)
	}
	return msg + ")", nil
}

// RemoveConnection removes a connection and persists to disk.
func (l *LazyQueryTool) RemoveConnection(name string) (string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	state, exists := l.connections[name]
	if !exists {
		return "", errors.ErrConnectionNotFound
	}

	// Close if connected
	if state.inner != nil {
		state.inner.db.Close()
	}
	if state.tunnelMgr != nil {
		state.tunnelMgr.Close()
	}

	delete(l.connections, name)

	// Remove from cfg.Connections slice
	filtered := make([]config.ConnectionEntry, 0, len(l.cfg.Connections)-1)
	for _, c := range l.cfg.Connections {
		if c.Name != name {
			filtered = append(filtered, c)
		}
	}
	l.cfg.Connections = filtered

	// Clear active if it was this connection
	if l.activeConn == name {
		l.activeConn = ""
	}

	if err := config.SaveConnections(l.cfg.ConnectionsFile, l.cfg.Connections); err != nil {
		return "", fmt.Errorf("failed to save: %v", err)
	}

	return fmt.Sprintf("Removed connection '%s'", name), nil
}

// UpdateConnection changes the host, description, and/or credential of an
// existing connection and persists to disk. Empty fields mean "leave unchanged";
// at least one must be provided. Changing the host or credential closes any
// cached connection so the next query reconnects with the new settings.
func (l *LazyQueryTool) UpdateConnection(name, host, description, credential string) (string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	state, exists := l.connections[name]
	if !exists {
		return "", errors.ErrConnectionNotFound
	}

	if host == "" && description == "" && credential == "" {
		return "", fmt.Errorf("nothing to update: provide a new host, description, and/or credential")
	}
	if credential != "" && !l.creds.Has(credential) {
		return "", errors.ErrCredentialNotFound
	}

	// A host or credential change invalidates any cached connection.
	if host != "" || credential != "" {
		if state.inner != nil {
			state.inner.db.Close()
			state.inner = nil
		}
		if state.tunnelMgr != nil {
			state.tunnelMgr.Close()
			state.tunnelMgr = nil
		}
	}
	if host != "" {
		state.host = host
	}
	if credential != "" {
		state.credential = credential
	}

	// Update cfg.Connections slice.
	for i, c := range l.cfg.Connections {
		if c.Name == name {
			if host != "" {
				l.cfg.Connections[i].Host = host
			}
			if description != "" {
				l.cfg.Connections[i].Description = description
			}
			if credential != "" {
				l.cfg.Connections[i].Credential = credential
			}
			break
		}
	}

	if err := config.SaveConnections(l.cfg.ConnectionsFile, l.cfg.Connections); err != nil {
		return "", fmt.Errorf("failed to save: %v", err)
	}

	var parts []string
	if host != "" {
		parts = append(parts, fmt.Sprintf("host %s", host))
	}
	if description != "" {
		parts = append(parts, fmt.Sprintf("description: %s", description))
	}
	if credential != "" {
		parts = append(parts, fmt.Sprintf("credential: %s", credential))
	}
	return fmt.Sprintf("Updated connection '%s' (%s)", name, strings.Join(parts, ", ")), nil
}

// ListConnections returns all available connections with their status.
func (l *LazyQueryTool) ListConnections() []ConnectionInfo {
	l.mu.Lock()
	defer l.mu.Unlock()

	infos := make([]ConnectionInfo, 0, len(l.cfg.Connections))
	for _, c := range l.cfg.Connections {
		infos = append(infos, ConnectionInfo{
			Name:        c.Name,
			Host:        c.Host,
			Description: c.Description,
			Credential:  c.Credential,
			Active:      c.Name == l.activeConn,
		})
	}
	return infos
}

// CredentialInfo re-exports credentials.CredentialInfo so the MCP layer does not
// need to import the credentials package directly.
type CredentialInfo = credentials.CredentialInfo

// AddCredential creates a new named credential set (password stored in the
// keychain, name+user persisted to disk).
func (l *LazyQueryTool) AddCredential(name, user, password string) (string, error) {
	if err := l.creds.Add(name, user, password); err != nil {
		return "", err
	}
	return fmt.Sprintf("Added credential '%s' (user: %s)", name, user), nil
}

// RemoveCredential deletes a named credential set. Connections still referencing
// it will fall back to failing at resolve time until re-pointed.
func (l *LazyQueryTool) RemoveCredential(name string) (string, error) {
	if err := l.creds.Remove(name); err != nil {
		return "", err
	}
	return fmt.Sprintf("Removed credential '%s'", name), nil
}

// ListCredentials returns all credential sets (default + named), without passwords.
func (l *LazyQueryTool) ListCredentials() []CredentialInfo {
	return l.creds.List()
}

// ensureConnected creates SSH tunnel and DB connection for the active connection if needed.
func (l *LazyQueryTool) ensureConnected(ctx context.Context) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	state := l.connections[l.activeConn]
	if state.inner != nil {
		return nil
	}

	user, password, err := l.creds.Resolve(state.credential)
	if err != nil {
		l.log.Error("Failed to resolve credential %q for %s: %v", state.credential, l.activeConn, err)
		return errors.ErrDBConnectionFailed
	}

	l.log.Info("Establishing SSH tunnel and DB connection to %s (%s) as %s", l.activeConn, state.host, user)

	mgr := tunnel.NewManager(l.cfg, l.log)
	if err := mgr.Connect(ctx); err != nil {
		l.log.Error("Failed to establish SSH tunnel: %v", err)
		return errors.ErrSSHConnectionFailed
	}

	dialerName := fmt.Sprintf("mysql+ssh-%p", mgr)
	mysql.RegisterDialContext(dialerName, func(ctx context.Context, addr string) (net.Conn, error) {
		return mgr.Client().Dial("tcp", addr)
	})

	dsn := fmt.Sprintf("%s:%s@%s(%s:%d)/%s?parseTime=true",
		user,
		password,
		dialerName,
		state.host,
		l.cfg.DB.Port,
		l.cfg.DB.Database,
	)

	sqlDB, err := sql.Open("mysql", dsn)
	if err != nil {
		l.log.Error("Failed to open database: %v", err)
		mgr.Close()
		return errors.ErrDBConnectionFailed
	}

	if err := sqlDB.PingContext(ctx); err != nil {
		l.log.Error("Failed to ping database: %v", err)
		sqlDB.Close()
		mgr.Close()
		return errors.ErrDBConnectionFailed
	}

	state.tunnelMgr = mgr
	state.inner = NewQueryTool(sqlDB, l.cfg, l.log)
	l.log.Info("Connected to %s (%s)", l.activeConn, state.host)
	return nil
}

// closeConnection tears down a specific connection.
func (l *LazyQueryTool) closeConnection(name string) {
	l.mu.Lock()
	defer l.mu.Unlock()

	state, exists := l.connections[name]
	if !exists {
		return
	}

	if state.inner != nil {
		state.inner.db.Close()
		state.inner = nil
	}
	if state.tunnelMgr != nil {
		state.tunnelMgr.Close()
		state.tunnelMgr = nil
	}
}

// CloseAll tears down all connections.
func (l *LazyQueryTool) CloseAll() {
	for name := range l.connections {
		l.closeConnection(name)
	}
}

// isConnectionError checks if the error is a connection-level failure.
func isConnectionError(err error) bool {
	if err == errors.ErrQueryExecutionFailed {
		return true
	}
	if _, ok := err.(*net.OpError); ok {
		return true
	}
	if _, ok := err.(*ssh.ExitError); ok {
		return true
	}
	return false
}
