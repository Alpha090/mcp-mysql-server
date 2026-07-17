package tools

import (
	"context"
	"database/sql"
	"fmt"
	"mcp-mysql-server/config"
	"mcp-mysql-server/errors"
	"mcp-mysql-server/logger"
	"mcp-mysql-server/tunnel"
	"net"
	"sync"

	"github.com/go-sql-driver/mysql"
	"golang.org/x/crypto/ssh"
)

// ConnectionInfo describes a named connection for listing.
type ConnectionInfo struct {
	Name        string
	Host        string
	Description string
	Active      bool
}

type connectionState struct {
	host      string
	tunnelMgr *tunnel.Manager
	inner     *QueryTool
}

// LazyQueryTool manages multiple named MySQL connections with lazy initialization.
type LazyQueryTool struct {
	cfg         *config.Config
	log         *logger.Logger
	mu          sync.Mutex
	activeConn  string
	connections map[string]*connectionState
}

// NewLazyQueryTool creates a new lazy query tool. No connection is active by default.
func NewLazyQueryTool(cfg *config.Config, log *logger.Logger) *LazyQueryTool {
	conns := make(map[string]*connectionState, len(cfg.Connections))
	for _, c := range cfg.Connections {
		conns[c.Name] = &connectionState{host: c.Host}
	}

	return &LazyQueryTool{
		cfg:         cfg,
		log:         log,
		activeConn:  "",
		connections: conns,
	}
}

// RunQuery establishes connections lazily, retries once on connection failure.
func (l *LazyQueryTool) RunQuery(ctx context.Context, query string) (interface{}, error) {
	if l.activeConn == "" {
		return nil, errors.ErrNoActiveConnection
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

// SwitchConnection changes the active connection by name.
func (l *LazyQueryTool) SwitchConnection(name string) (string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	state, exists := l.connections[name]
	if !exists {
		return "", errors.ErrConnectionNotFound
	}

	l.activeConn = name
	return fmt.Sprintf("Switched to connection '%s' (host: %s)", name, state.host), nil
}

// AddConnection adds a new connection and persists to disk.
func (l *LazyQueryTool) AddConnection(name, host, description string) (string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	if _, exists := l.connections[name]; exists {
		return "", fmt.Errorf("connection '%s' already exists", name)
	}

	l.connections[name] = &connectionState{host: host}
	l.cfg.Connections = append(l.cfg.Connections, config.ConnectionEntry{Name: name, Host: host, Description: description})

	if err := config.SaveConnections(l.cfg.ConnectionsFile, l.cfg.Connections); err != nil {
		return "", fmt.Errorf("failed to save: %v", err)
	}

	if description != "" {
		return fmt.Sprintf("Added connection '%s' (host: %s, description: %s)", name, host, description), nil
	}
	return fmt.Sprintf("Added connection '%s' (host: %s)", name, host), nil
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

// UpdateConnection changes the host and/or description of an existing connection
// and persists to disk. Empty host or description means "leave unchanged"; at
// least one must be provided.
func (l *LazyQueryTool) UpdateConnection(name, host, description string) (string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	state, exists := l.connections[name]
	if !exists {
		return "", errors.ErrConnectionNotFound
	}

	if host == "" && description == "" {
		return "", fmt.Errorf("nothing to update: provide a new host and/or description")
	}

	if host != "" {
		// Close existing connection since the host is changing.
		if state.inner != nil {
			state.inner.db.Close()
			state.inner = nil
		}
		if state.tunnelMgr != nil {
			state.tunnelMgr.Close()
			state.tunnelMgr = nil
		}
		state.host = host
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
			break
		}
	}

	if err := config.SaveConnections(l.cfg.ConnectionsFile, l.cfg.Connections); err != nil {
		return "", fmt.Errorf("failed to save: %v", err)
	}

	switch {
	case host != "" && description != "":
		return fmt.Sprintf("Updated connection '%s' to host %s (description: %s)", name, host, description), nil
	case host != "":
		return fmt.Sprintf("Updated connection '%s' to host %s", name, host), nil
	default:
		return fmt.Sprintf("Updated connection '%s' description to: %s", name, description), nil
	}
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
			Active:      c.Name == l.activeConn,
		})
	}
	return infos
}

// ensureConnected creates SSH tunnel and DB connection for the active connection if needed.
func (l *LazyQueryTool) ensureConnected(ctx context.Context) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	state := l.connections[l.activeConn]
	if state.inner != nil {
		return nil
	}

	l.log.Info("Establishing SSH tunnel and DB connection to %s (%s)", l.activeConn, state.host)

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
		l.cfg.DB.User,
		l.cfg.DB.Password,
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
