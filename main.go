package main

import (
	"context"
	"mcp-mysql-server/config"
	"mcp-mysql-server/db"
	"mcp-mysql-server/errors"
	"mcp-mysql-server/logger"
	"mcp-mysql-server/mcp"
	"mcp-mysql-server/tools"
	"mcp-mysql-server/tunnel"
	"os"
	"os/signal"
	"syscall"
)

// main is the application entry point.
func main() {
	ctx := context.Background()

	app, err := initializeApp(ctx)
	if err != nil {
		log := logger.New()
		log.Error("Failed to initialize app: %v", err)
		os.Exit(1)
	}

	if err := app.Run(ctx); err != nil {
		log := logger.New()
		log.Error("App failed: %v", err)
		os.Exit(1)
	}
}

// App holds the application components.
type App struct {
	cfg       *config.Config
	log       *logger.Logger
	tunnelMgr *tunnel.Manager
	dbConn    *db.Connection
	server    *mcp.Server
}

// initializeApp sets up all application components.
func initializeApp(ctx context.Context) (*App, error) {
	log := logger.New()

	cfg, err := config.Load()
	if err != nil {
		log.Error("Failed to load configuration: %v", err)
		return nil, errors.ErrConfigInvalid
	}

	tunnelMgr := tunnel.NewManager(cfg, log)
	if err := tunnelMgr.Connect(ctx); err != nil {
		log.Error("Failed to establish SSH tunnel: %v", err)
		return nil, err
	}

	dbConn := db.NewConnection(cfg, log)
	if err := dbConn.Connect(ctx, tunnelMgr); err != nil {
		log.Error("Failed to connect to database: %v", err)
		tunnelMgr.Close()
		return nil, err
	}

	queryTool := tools.NewQueryTool(dbConn.DB(), cfg, log)
	server := mcp.NewServer(queryTool, log)

	return &App{
		cfg:       cfg,
		log:       log,
		tunnelMgr: tunnelMgr,
		dbConn:    dbConn,
		server:    server,
	}, nil
}

// Run starts the MCP server and handles graceful shutdown.
func (a *App) Run(ctx context.Context) error {
	// Setup signal handling for graceful shutdown
	sigChan := make(chan os.Signal, 1)
	signal.Notify(sigChan, os.Interrupt, syscall.SIGTERM)

	// Start server in goroutine
	errChan := make(chan error, 1)
	go func() {
		errChan <- a.server.Run(ctx)
	}()

	// Wait for signal or error
	select {
	case sig := <-sigChan:
		a.log.Info("Received signal: %v, shutting down", sig)
	case err := <-errChan:
		if err != nil {
			return err
		}
	}

	// Cleanup
	a.cleanup()
	return nil
}

// cleanup closes all connections.
func (a *App) cleanup() {
	if a.dbConn != nil {
		if err := a.dbConn.Close(); err != nil {
			a.log.Error("Error closing database connection: %v", err)
		}
	}
	if a.tunnelMgr != nil {
		if err := a.tunnelMgr.Close(); err != nil {
			a.log.Error("Error closing SSH tunnel: %v", err)
		}
	}
}
