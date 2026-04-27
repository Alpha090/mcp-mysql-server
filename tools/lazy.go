package tools

import (
	"context"
	"database/sql"
	"fmt"
	"mcp-mysql-server/config"
	"mcp-mysql-server/db"
	"mcp-mysql-server/errors"
	"mcp-mysql-server/logger"
	"mcp-mysql-server/tunnel"
	"net"
	"sync"

	"github.com/go-sql-driver/mysql"
	"golang.org/x/crypto/ssh"
)

// LazyQueryTool wraps QueryTool with lazy SSH tunnel and DB connection.
// Connections are established on the first query and reconnected on failure.
type LazyQueryTool struct {
	cfg       *config.Config
	log       *logger.Logger
	mu        sync.Mutex
	tunnelMgr *tunnel.Manager
	dbConn    *db.Connection
	inner     *QueryTool
}

// NewLazyQueryTool creates a new lazy query tool.
func NewLazyQueryTool(cfg *config.Config, log *logger.Logger) *LazyQueryTool {
	return &LazyQueryTool{
		cfg: cfg,
		log: log,
	}
}

// RunQuery establishes connections lazily, retries once on connection failure.
func (l *LazyQueryTool) RunQuery(ctx context.Context, query string) (interface{}, error) {
	if err := l.ensureConnected(ctx); err != nil {
		return nil, err
	}

	result, err := l.inner.RunQuery(ctx, query)
	if err == nil {
		return result, nil
	}

	// If query failed due to connection issue, reconnect and retry once
	if !isConnectionError(err) {
		return nil, err
	}

	l.log.Info("Connection error detected, reconnecting")
	l.closeConnections()

	if err := l.ensureConnected(ctx); err != nil {
		return nil, err
	}

	return l.inner.RunQuery(ctx, query)
}

// ensureConnected creates SSH tunnel and DB connection if not already connected.
func (l *LazyQueryTool) ensureConnected(ctx context.Context) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	if l.inner != nil {
		return nil
	}

	if l.cfg.DB.Host == "" {
		l.log.Error("DB_HOST not set, provide db_host in run_query arguments")
		return errors.ErrConfigInvalid
	}

	l.log.Info("Establishing SSH tunnel and DB connection to %s", l.cfg.DB.Host)

	mgr := tunnel.NewManager(l.cfg, l.log)
	if err := mgr.Connect(ctx); err != nil {
		l.log.Error("Failed to establish SSH tunnel: %v", err)
		return errors.ErrSSHConnectionFailed
	}

	// Register custom dialer for MySQL using the SSH client
	dialerName := fmt.Sprintf("mysql+ssh-%p", mgr)
	mysql.RegisterDialContext(dialerName, func(ctx context.Context, addr string) (net.Conn, error) {
		return mgr.Client().Dial("tcp", addr)
	})

	dsn := fmt.Sprintf("%s:%s@%s(%s:%d)/%s?parseTime=true",
		l.cfg.DB.User,
		l.cfg.DB.Password,
		dialerName,
		l.cfg.DB.Host,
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

	l.tunnelMgr = mgr
	l.inner = NewQueryTool(sqlDB, l.cfg, l.log)
	l.log.Info("SSH tunnel and DB connection established to %s", l.cfg.DB.Host)
	return nil
}

// closeConnections tears down existing connections.
func (l *LazyQueryTool) closeConnections() {
	l.mu.Lock()
	defer l.mu.Unlock()

	if l.inner != nil {
		l.inner.db.Close()
		l.inner = nil
	}
	if l.tunnelMgr != nil {
		l.tunnelMgr.Close()
		l.tunnelMgr = nil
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
