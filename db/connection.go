package db

import (
	"context"
	"database/sql"
	"fmt"
	"net"
	"mcp-mysql-server/config"
	"mcp-mysql-server/errors"
	"mcp-mysql-server/logger"
	"mcp-mysql-server/tunnel"

	"github.com/go-sql-driver/mysql"
	_ "github.com/go-sql-driver/mysql"
)

// Connection manages database connection through SSH tunnel.
type Connection struct {
	db  *sql.DB
	cfg *config.Config
	log *logger.Logger
}

// NewConnection creates a new database connection manager.
func NewConnection(cfg *config.Config, log *logger.Logger) *Connection {
	return &Connection{
		cfg: cfg,
		log: log,
	}
}

// Connect establishes a MySQL connection through the SSH tunnel.
func (c *Connection) Connect(ctx context.Context, tunnelMgr *tunnel.Manager) error {
	// Register custom dialer for MySQL
	sshClient := tunnelMgr.Client()
	mysql.RegisterDial("mysql+tcp", func(addr string) (net.Conn, error) {
		return sshClient.Dial("tcp", addr)
	})

	// Format DSN with custom network
	dsn := fmt.Sprintf("%s:%s@mysql+tcp(%s:%d)/%s?parseTime=true",
		c.cfg.DB.User,
		c.cfg.DB.Password,
		c.cfg.DB.Host,
		c.cfg.DB.Port,
		c.cfg.DB.Database,
	)

	db, err := sql.Open("mysql", dsn)
	if err != nil {
		c.log.Error("Failed to open database connection: %v", err)
		return errors.ErrDBConnectionFailed
	}

	// Test connection
	if err := db.PingContext(ctx); err != nil {
		c.log.Error("Failed to ping database: %v", err)
		db.Close()
		return errors.ErrDBConnectionFailed
	}

	c.db = db
	c.log.Info("Database connection established")
	return nil
}

// DB returns the database connection.
func (c *Connection) DB() *sql.DB {
	return c.db
}

// Close closes the database connection.
func (c *Connection) Close() error {
	if c.db != nil {
		return c.db.Close()
	}
	return nil
}

