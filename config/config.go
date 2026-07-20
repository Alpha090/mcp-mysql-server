package config

import (
	"fmt"
	"mcp-mysql-server/errors"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/joho/godotenv"
)

// Config holds all configuration for the MCP MySQL server.
type Config struct {
	SSH             SSHConfig
	DB              DBConfig
	Sec             SecurityConfig
	Connections     []ConnectionEntry
	ConnectionsFile string
}

// SSHConfig holds SSH tunnel configuration.
type SSHConfig struct {
	Host     string
	Port     int
	User     string
	KeyPath  string
	AuthSock string
}

// DBConfig holds MySQL database configuration.
type DBConfig struct {
	Host     string
	Port     int
	User     string
	Password string
	Database string
}

// SecurityConfig holds security and feature flags.
//
// Query permissions are three independent toggles:
//   - AllowReadWrite: SELECT, INSERT, UPDATE, DELETE
//   - AllowDDL:       ALTER, DROP, TRUNCATE
//   - AllowAll:       any statement (dangerous); overrides the other two
type SecurityConfig struct {
	AllowReadWrite bool
	AllowDDL       bool
	AllowAll       bool
	LogQueries     bool
	MaxQueryTime   time.Duration
	MaxRows        int
}

// Load reads configuration from environment variables.
// It automatically loads .env file if present in the current directory.
func Load() (*Config, error) {
	// Try to load .env file (ignore error if file doesn't exist)
	_ = godotenv.Load()

	cfg := &Config{
		SSH: SSHConfig{
			Host:     getEnv("SSH_HOST", ""),
			Port:     getEnvInt("SSH_PORT", 22),
			User:     getEnv("SSH_USER", ""),
			KeyPath:  expandHome(getEnv("SSH_KEY_PATH", "")),
			AuthSock: os.Getenv("SSH_AUTH_SOCK"),
		},
		DB: DBConfig{
			Host:     getEnv("DB_HOST", ""),
			Port:     getEnvInt("DB_PORT", 3306),
			User:     getEnv("DB_USER", ""),
			Password: getEnv("DB_PASSWORD", ""),
			Database: getEnv("DB_NAME", ""),
		},
		Sec: SecurityConfig{
			AllowReadWrite: getEnvBool("ALLOW_READ_WRITE", true),
			AllowDDL:       getEnvBool("ALLOW_DDL", false),
			AllowAll:       getEnvBool("ALLOW_ALL", false),
			LogQueries:     getEnvBool("LOG_QUERIES", false),
			MaxQueryTime:   getEnvDuration("MAX_QUERY_TIME", 30*time.Second),
			MaxRows:        getEnvInt("MAX_ROWS", 1000),
		},
	}

	// Load connections from JSON file. Defaults to a per-user location so the
	// add_connection tool can persist without any manual directory setup.
	connPath := expandHome(getEnv("CONNECTIONS_FILE", "~/.config/mysql-mcp/connections.json"))
	cfg.ConnectionsFile = connPath
	conns, err := LoadConnections(connPath)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", errors.ErrConfigInvalid, err)
	}
	if conns != nil {
		cfg.Connections = conns
	}

	if err := cfg.validate(); err != nil {
		return nil, err
	}

	return cfg, nil
}

// validate checks that required configuration is present.
func (c *Config) validate() error {
	var missing []string

	if c.SSH.Host == "" {
		missing = append(missing, "SSH_HOST")
	}
	if c.SSH.User == "" {
		missing = append(missing, "SSH_USER")
	}
	if c.SSH.KeyPath == "" && c.SSH.AuthSock == "" {
		missing = append(missing, "SSH_KEY_PATH or SSH_AUTH_SOCK")
	}
	if c.DB.User == "" {
		missing = append(missing, "DB_USER")
	}
	if c.DB.Database == "" {
		missing = append(missing, "DB_NAME")
	}

	if len(missing) > 0 {
		return fmt.Errorf("%w: missing required configuration: %v", errors.ErrConfigInvalid, missing)
	}
	return nil
}

// expandHome expands a leading "~" or "~/" to the user's home directory so
// config values like "~/.ssh/id_rsa" work without the caller pre-expanding.
func expandHome(path string) string {
	if path == "~" || path == "" {
		if path == "" {
			return ""
		}
		if home, err := os.UserHomeDir(); err == nil {
			return home
		}
		return path
	}
	if len(path) >= 2 && path[:2] == "~/" {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, path[2:])
		}
	}
	return path
}

func getEnv(key, defaultValue string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return defaultValue
}

func getEnvInt(key string, defaultValue int) int {
	if v := os.Getenv(key); v != "" {
		if i, err := strconv.Atoi(v); err == nil {
			return i
		}
	}
	return defaultValue
}

func getEnvBool(key string, defaultValue bool) bool {
	if v := os.Getenv(key); v != "" {
		if b, err := strconv.ParseBool(v); err == nil {
			return b
		}
	}
	return defaultValue
}

func getEnvDuration(key string, defaultValue time.Duration) time.Duration {
	if v := os.Getenv(key); v != "" {
		if d, err := time.ParseDuration(v); err == nil {
			return d
		}
	}
	return defaultValue
}
