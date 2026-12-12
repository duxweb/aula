package setup

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/BurntSushi/toml"
	"github.com/duxweb/aula/internal/sqlitedsn"
	"github.com/duxweb/runa/crypt"
	"github.com/gofrs/flock"
)

var tablePrefixPattern = regexp.MustCompile(`^[a-zA-Z0-9_]{0,32}$`)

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
	return ReadDatabaseConfig(filepath.Join(manager.root, "config", "database.toml"))
}

// ReadDatabaseConfig decodes the same TOML format for applications and standalone commands.
func ReadDatabaseConfig(path string) (DatabaseConfig, error) {
	var config DatabaseConfig
	_, err := toml.DecodeFile(path, &config)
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
	if !tablePrefixPattern.MatchString(config.TablePrefix) {
		return fmt.Errorf("setup: invalid table prefix %q", config.TablePrefix)
	}
	if config.Driver == "sqlite" && sqlitedsn.Memory(config.DSN) {
		return errors.New("setup: installation requires a persistent SQLite file")
	}
	if err := test(ctx, config); err != nil {
		return err
	}
	if _, err := manager.ensureAppSecretLocked(); err != nil {
		return err
	}
	var content bytes.Buffer
	if err := toml.NewEncoder(&content).Encode(config); err != nil {
		return err
	}
	return writeNewFile(filepath.Join(manager.root, "config", "database.toml"), content.Bytes())
}

// EnsureAppSecret guarantees config/app.toml contains a non-empty root secret.
// If config/app.toml already has a secret, it is preserved untouched; otherwise
// a cryptographically random 64-hex key is generated and persisted with mode 0600.
func (manager *Manager) EnsureAppSecret() (string, error) {
	manager.mu.Lock()
	defer manager.mu.Unlock()
	return manager.ensureAppSecretLocked()
}

func (manager *Manager) ensureAppSecretLocked() (string, error) {
	path := filepath.Join(manager.root, "config", "app.toml")
	existing, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	if len(existing) > 0 {
		var parsed struct {
			Secret string `toml:"secret"`
		}
		if _, err := toml.Decode(string(existing), &parsed); err != nil {
			return "", fmt.Errorf("setup: parse config/app.toml: %w", err)
		}
		if secret := strings.TrimSpace(parsed.Secret); secret != "" {
			return secret, nil
		}
	}
	secret, err := crypt.GenerateKey()
	if err != nil {
		return "", err
	}
	if err := crypt.UpdateConfigFile(path, secret, nil); err != nil {
		return "", err
	}
	return secret, nil
}

// Complete records a successful administrator creation before publishing the installation lock.
// A crash between an external commit and its receipt can repeat createAdmin, so that callback
// must recognize an already committed creation.
func (manager *Manager) Complete(ctx context.Context, createAdmin func(context.Context) error) error {
	manager.mu.Lock()
	defer manager.mu.Unlock()
	dir := filepath.Join(manager.root, "storage")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	// Keep the inode stable. The OS releases the lock when its owning process exits.
	guard := flock.New(filepath.Join(dir, "install.guard"))
	held, err := guard.TryLock()
	if err != nil {
		return err
	}
	if !held {
		return errors.New("setup: another installation is in progress")
	}
	defer guard.Close()
	state, err := manager.State()
	if err != nil {
		return err
	}
	if state != Installing {
		return errors.New("setup: installation is not awaiting an administrator")
	}
	// Older installers used a timestamped marker. New attempts use only the OS lock.
	legacy := filepath.Join(dir, "install.pending")
	if info, err := os.Stat(legacy); err == nil {
		if time.Since(info.ModTime()) <= 10*time.Minute {
			return errors.New("setup: another installation is in progress")
		}
		if err := os.Remove(legacy); err != nil {
			return err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}

	receipt := filepath.Join(dir, "install.created")
	created, err := exists(receipt)
	if err != nil {
		return err
	}
	if !created {
		if createAdmin == nil {
			return errors.New("setup: administrator creation handler is required")
		}
		if err := createAdmin(ctx); err != nil {
			return err
		}
		if err := writeNewFile(receipt, []byte(time.Now().UTC().Format(time.RFC3339)+"\n")); err != nil {
			return err
		}
	}
	return os.Rename(receipt, filepath.Join(dir, "install.lock"))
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
	if err := os.Link(file.Name(), path); err != nil {
		if !linkFallbackErr(err) {
			return err
		}
		target, openErr := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if openErr != nil {
			return openErr
		}
		if _, writeErr := target.Write(content); writeErr != nil {
			_ = target.Close()
			_ = os.Remove(path)
			return writeErr
		}
		if syncErr := target.Sync(); syncErr != nil {
			_ = target.Close()
			_ = os.Remove(path)
			return syncErr
		}
		return target.Close()
	}
	return nil
}

func linkFallbackErr(err error) bool {
	return errors.Is(err, syscall.EXDEV) ||
		errors.Is(err, syscall.EPERM) ||
		errors.Is(err, syscall.ENOTSUP) ||
		errors.Is(err, syscall.EOPNOTSUPP) ||
		errors.Is(err, errors.ErrUnsupported)
}
