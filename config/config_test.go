package config

import (
	"os"
	"testing"
)

func TestLoad_MinimalConfig(t *testing.T) {
	// Set minimal required environment variables
	os.Setenv("SSH_HOST", "test.example.com")
	os.Setenv("SSH_USER", "testuser")
	os.Setenv("SSH_KEY_PATH", "/path/to/key")
	os.Setenv("DB_HOST", "db.example.com")
	os.Setenv("DB_USER", "dbuser")
	os.Setenv("DB_NAME", "testdb")
	defer func() {
		os.Unsetenv("SSH_HOST")
		os.Unsetenv("SSH_USER")
		os.Unsetenv("SSH_KEY_PATH")
		os.Unsetenv("DB_HOST")
		os.Unsetenv("DB_USER")
		os.Unsetenv("DB_NAME")
	}()

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Failed to load config: %v", err)
	}

	if cfg.SSH.Host != "test.example.com" {
		t.Errorf("Expected SSH host 'test.example.com', got '%s'", cfg.SSH.Host)
	}

	if cfg.DB.Host != "db.example.com" {
		t.Errorf("Expected DB host 'db.example.com', got '%s'", cfg.DB.Host)
	}
}

func TestLoad_Defaults(t *testing.T) {
	os.Setenv("SSH_HOST", "test.example.com")
	os.Setenv("SSH_USER", "testuser")
	os.Setenv("SSH_KEY_PATH", "/path/to/key")
	os.Setenv("DB_HOST", "db.example.com")
	os.Setenv("DB_USER", "dbuser")
	os.Setenv("DB_NAME", "testdb")
	defer func() {
		os.Unsetenv("SSH_HOST")
		os.Unsetenv("SSH_USER")
		os.Unsetenv("SSH_KEY_PATH")
		os.Unsetenv("DB_HOST")
		os.Unsetenv("DB_USER")
		os.Unsetenv("DB_NAME")
	}()

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Failed to load config: %v", err)
	}

	// Test defaults
	if cfg.SSH.Port != 22 {
		t.Errorf("Expected default SSH port 22, got %d", cfg.SSH.Port)
	}

	if cfg.DB.Port != 3306 {
		t.Errorf("Expected default DB port 3306, got %d", cfg.DB.Port)
	}

	if !cfg.Sec.AllowInsert {
		t.Error("Expected default AllowInsert to be true")
	}

	if !cfg.Sec.AllowUpdate {
		t.Error("Expected default AllowUpdate to be true")
	}

	if cfg.Sec.AllowDelete {
		t.Error("Expected default AllowDelete to be false")
	}
}

