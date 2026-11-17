package assets

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"sort"
	"strings"
	"sync"
)

// Registry stores read-only module asset filesystems.
type Registry struct {
	mu      sync.RWMutex
	modules map[string]fs.FS
}

// NewRegistry creates an empty asset registry.
func NewRegistry() *Registry { return &Registry{modules: make(map[string]fs.FS)} }

// Unregister removes a module's assets after its process has been stopped.
func (registry *Registry) Unregister(module string) {
	registry.mu.Lock()
	defer registry.mu.Unlock()
	delete(registry.modules, module)
}

// Register associates a module name with its embedded or development filesystem.
func (registry *Registry) Register(module string, filesystem fs.FS) error {
	if !validModule(module) {
		return fmt.Errorf("assets: invalid module name %q", module)
	}
	if filesystem == nil {
		return fmt.Errorf("assets: filesystem is required")
	}
	registry.mu.Lock()
	defer registry.mu.Unlock()
	if _, exists := registry.modules[module]; exists {
		return fmt.Errorf("assets: module %q is already registered", module)
	}
	registry.modules[module] = filesystem
	return nil
}

// Open returns a module asset after validating its relative path.
func (registry *Registry) Open(module, name string) (fs.File, error) {
	if !validModule(module) || name == "." || !fs.ValidPath(name) {
		return nil, fs.ErrInvalid
	}
	registry.mu.RLock()
	filesystem, exists := registry.modules[module]
	registry.mu.RUnlock()
	if !exists {
		return nil, fs.ErrNotExist
	}
	return filesystem.Open(path.Clean(name))
}

// Modules returns the registered module names in stable order.
func (registry *Registry) Modules() []string {
	registry.mu.RLock()
	defer registry.mu.RUnlock()
	modules := make([]string, 0, len(registry.modules))
	for module := range registry.modules {
		modules = append(modules, module)
	}
	sort.Strings(modules)
	return modules
}

// Locales returns locale names exposed by registered modules.
func (registry *Registry) Locales() []string {
	locales := make(map[string]struct{})
	for _, module := range registry.Modules() {
		filesystem, err := registry.moduleFS(module)
		if err != nil {
			continue
		}
		entries, err := fs.ReadDir(filesystem, "locales")
		if err != nil {
			continue
		}
		for _, entry := range entries {
			name := entry.Name()
			if entry.IsDir() || !strings.HasSuffix(name, ".json") {
				continue
			}
			locale := strings.TrimSuffix(name, ".json")
			if validLocale(locale) {
				locales[locale] = struct{}{}
			}
		}
	}
	result := make([]string, 0, len(locales))
	for locale := range locales {
		result = append(result, locale)
	}
	sort.Strings(result)
	return result
}

func (registry *Registry) moduleFS(module string) (fs.FS, error) {
	registry.mu.RLock()
	filesystem, exists := registry.modules[module]
	registry.mu.RUnlock()
	if !exists {
		return nil, fs.ErrNotExist
	}
	return filesystem, nil
}

// FS returns one module's read-only asset filesystem.
func (registry *Registry) FS(module string) (fs.FS, error) { return registry.moduleFS(module) }

// Messages merges namespaced module translations for a locale.
func (registry *Registry) Messages(locale string) (map[string]string, error) {
	if !validLocale(locale) {
		return nil, fmt.Errorf("assets: invalid locale %q", locale)
	}
	result := make(map[string]string)
	for _, module := range registry.Modules() {
		file, err := registry.Open(module, path.Join("locales", locale+".json"))
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			return nil, err
		}
		var messages map[string]string
		decodeErr := json.NewDecoder(file).Decode(&messages)
		closeErr := file.Close()
		if decodeErr != nil {
			return nil, fmt.Errorf("assets: decode %s locale for %s: %w", locale, module, decodeErr)
		}
		if closeErr != nil {
			return nil, closeErr
		}
		for key, value := range messages {
			if _, exists := result[key]; exists {
				return nil, fmt.Errorf("assets: duplicate translation key %q in locale %s", key, locale)
			}
			result[key] = value
		}
	}
	return result, nil
}

// ExtensionURLs returns registered module extension entry points.
func (registry *Registry) ExtensionURLs(prefix string) []string {
	urls := make([]string, 0)
	for _, module := range registry.Modules() {
		file, err := registry.Open(module, "ext/index.js")
		if err != nil {
			continue
		}
		_ = file.Close()
		urls = append(urls, strings.TrimRight(prefix, "/")+"/"+module+"/ext/index.js")
	}
	return urls
}

func validModule(module string) bool {
	return module != "" && module != "." && fs.ValidPath(module) && !strings.Contains(module, "/")
}

func validLocale(locale string) bool {
	if locale == "" || strings.HasPrefix(locale, "-") || strings.HasSuffix(locale, "-") || strings.Contains(locale, "--") {
		return false
	}
	for _, char := range locale {
		if char != '-' && (char < '0' || char > '9') && (char < 'A' || char > 'Z') && (char < 'a' || char > 'z') {
			return false
		}
	}
	return true
}
