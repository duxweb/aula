package setup

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/BurntSushi/toml"
)

// State identifies the project's installation phase.
type State string

const (
	Unconfigured State = "unconfigured"
	Installing   State = "installing"
	Ready        State = "ready"
)

// DatabaseConfig is the persisted database connection configuration.
type DatabaseConfig struct {
	Driver      string              `toml:"driver" json:"driver"`
	DSN         string              `toml:"dsn" json:"dsn"`
	TablePrefix string              `toml:"table_prefix" json:"table_prefix,omitempty"`
	Extensions  []DatabaseExtension `toml:"extensions,omitempty" json:"extensions,omitempty"`
}

type DatabaseExtension struct {
	Name   string         `toml:"name" json:"name"`
	Config map[string]any `toml:"config,omitempty" json:"config,omitempty"`
}

// Manager owns the installation files and serializes installer requests.
type Manager struct {
	root string
	mu   sync.Mutex
}

// New creates a manager rooted in a project directory.
func New(root string) *Manager {
	if root == "" {
		root = "."
	}
	return &Manager{root: root}
}

// Root returns the project directory.
func (manager *Manager) Root() string { return manager.root }

// State reads the current installation files.
func (manager *Manager) State() (State, error) {
	configured, err := exists(filepath.Join(manager.root, "config", "database.toml"))
	if err != nil {
		return "", err
	}
	installed, err := exists(filepath.Join(manager.root, "storage", "install.lock"))
	if err != nil {
		return "", err
	}
	if installed && !configured {
		return "", fmt.Errorf("setup: installation lock exists without database configuration")
	}
	if !configured {
		return Unconfigured, nil
	}
	if !installed {
		return Installing, nil
	}
	return Ready, nil
}

// Database reads the configured database connection.
func (manager *Manager) Database() (DatabaseConfig, error) {
	var config DatabaseConfig
	_, err := toml.DecodeFile(filepath.Join(manager.root, "config", "database.toml"), &config)
	return config, err
}

// Configure validates and atomically persists the first database configuration.
func (manager *Manager) Configure(ctx context.Context, config DatabaseConfig, test func(context.Context, DatabaseConfig) error) error {
	manager.mu.Lock()
	defer manager.mu.Unlock()
	state, err := manager.State()
	if err != nil {
		return err
	}
	if state != Unconfigured {
		return fmt.Errorf("setup: database is already configured")
	}
	if config.Driver == "" || config.DSN == "" || test == nil {
		return fmt.Errorf("setup: database driver, DSN, and connection test are required")
	}
	if config.Driver == "sqlite" && (config.DSN == ":memory:" || strings.HasPrefix(config.DSN, "file::memory:") || strings.Contains(config.DSN, "mode=memory")) {
		return errors.New("setup: installation requires a persistent SQLite file")
	}
	if err := test(ctx, config); err != nil {
		return err
	}
	var content bytes.Buffer
	if err := toml.NewEncoder(&content).Encode(config); err != nil {
		return err
	}
	return writeNewFile(filepath.Join(manager.root, "config", "database.toml"), content.Bytes())
}

// Complete creates the first administrator once, then writes the installation lock.
func (manager *Manager) Complete(ctx context.Context, createAdmin func(context.Context) error) error {
	manager.mu.Lock()
	defer manager.mu.Unlock()
	state, err := manager.State()
	if err != nil {
		return err
	}
	if state != Installing {
		return fmt.Errorf("setup: installation is not awaiting an administrator")
	}
	if createAdmin == nil {
		return fmt.Errorf("setup: administrator creation handler is required")
	}
	guardPath := filepath.Join(manager.root, "storage", "install.pending")
	if err := os.MkdirAll(filepath.Dir(guardPath), 0o755); err != nil {
		return err
	}
	guard, err := os.OpenFile(guardPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("setup: another installation is in progress: %w", err)
	}
	_ = guard.Close()
	defer os.Remove(guardPath)
	if err := createAdmin(ctx); err != nil {
		return err
	}
	return writeNewFile(filepath.Join(manager.root, "storage", "install.lock"), []byte(time.Now().UTC().Format(time.RFC3339)+"\n"))
}

func exists(path string) (bool, error) {
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !info.Mode().IsRegular() {
		return false, fmt.Errorf("setup: %s is not a regular file", path)
	}
	return true, nil
}

func writeNewFile(path string, content []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".setup-*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if err := file.Chmod(0o600); err != nil {
		_ = file.Close()
		return err
	}
	if _, err := file.Write(content); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Sync(); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Link(file.Name(), path)
}
