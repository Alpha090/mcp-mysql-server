package main

import (
	"context"
	"mcp-mysql-server/config"
	"mcp-mysql-server/credentials"
	"mcp-mysql-server/errors"
	"mcp-mysql-server/logger"
	"mcp-mysql-server/mcp"
	"mcp-mysql-server/tools"
	"os"
	"os/signal"
	"path/filepath"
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
	cfg    *config.Config
	log    *logger.Logger
	server *mcp.Server
}

// initializeApp sets up all application components.
// SSH tunnel and DB connection are deferred to the first query.
func initializeApp(ctx context.Context) (*App, error) {
	log := logger.New()

	cfg, err := config.Load()
	if err != nil {
		log.Error("Failed to load configuration: %v", err)
		return nil, errors.ErrConfigInvalid
	}

	// Credential sets live beside the connections file. The "default" set is
	// seeded from the plugin-config DB_USER/DB_PASSWORD.
	credsPath := filepath.Join(filepath.Dir(cfg.ConnectionsFile), "credentials.json")
	creds, err := credentials.NewStore(cfg.DB.User, cfg.DB.Password, credsPath)
	if err != nil {
		log.Error("Failed to load credentials: %v", err)
		return nil, errors.ErrConfigInvalid
	}

	queryTool := tools.NewLazyQueryTool(cfg, creds, log)
	server := mcp.NewServer(queryTool, log)

	return &App{
		cfg:    cfg,
		log:    log,
		server: server,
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
	// Cleanup is handled by the lazy query tool
}
