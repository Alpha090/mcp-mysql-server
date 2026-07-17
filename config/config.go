package config

import (
	"fmt"
	"mcp-mysql-server/errors"
	"os"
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
type SecurityConfig struct {
	AllowInsert  bool
	AllowUpdate  bool
	AllowDelete  bool
	LogQueries   bool
	MaxQueryTime time.Duration
	MaxRows      int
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
			KeyPath:  getEnv("SSH_KEY_PATH", ""),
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
			AllowInsert:  getEnvBool("ALLOW_INSERT", true),
			AllowUpdate:  getEnvBool("ALLOW_UPDATE", true),
			AllowDelete:  getEnvBool("ALLOW_DELETE", false),
			LogQueries:   getEnvBool("LOG_QUERIES", false),
			MaxQueryTime: getEnvDuration("MAX_QUERY_TIME", 30*time.Second),
			MaxRows:      getEnvInt("MAX_ROWS", 1000),
		},
	}

	// Load connections from JSON file
	connPath := getEnv("CONNECTIONS_FILE", "connections.json")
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
