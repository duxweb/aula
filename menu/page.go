package menu

import (
	"fmt"
	"io/fs"
	"slices"
	"strings"
	"sync"
)

// PageRoute is a frontend page a module registers: its address, its source
// and the title and icon a menu inherits from it. The name is also the
// permission the page requires when it matches a registered API route name.
type PageRoute struct {
	Name string `json:"name"`
	Path string `json:"path"`
	// Page is a JSON page source inside the module's assets.
	Page string `json:"page,omitempty"`
	// Module is an ES module page source inside the module's assets.
	Module   string `json:"module,omitempty"`
	Title    string `json:"title,omitempty"`
	TitleKey string `json:"title_key,omitempty"`
	Icon     string `json:"icon,omitempty"`
	// Owner is the module whose assets hold the source.
	Owner string `json:"owner,omitempty"`
}

// HasParams reports whether the address needs values a menu cannot supply.
func (page PageRoute) HasParams() bool {
	return strings.Contains(page.Path, "{") || strings.Contains(page.Path, ":")
}

// PageRegistry stores the page routes contributed by modules.
type PageRegistry struct {
	mu    sync.RWMutex
	items []PageRoute
}

// NewPageRegistry creates an empty page registry.
func NewPageRegistry() *PageRegistry { return &PageRegistry{} }

// Add registers page routes atomically, rejecting invalid or duplicate ones.
func (registry *PageRegistry) Add(pages ...PageRoute) error {
	registry.mu.Lock()
	defer registry.mu.Unlock()
	names, paths := map[string]bool{}, map[string]bool{}
	// The installer's pages are served alone, before installation completes,
	// so its addresses never meet the application's.
	address := func(page PageRoute) string {
		if page.Owner == "install" {
			return "install:" + page.Path
		}
		return page.Path
	}
	for _, page := range registry.items {
		names[page.Name], paths[address(page)] = true, true
	}
	for _, page := range pages {
		if page.Name == "" || strings.TrimSpace(page.Name) != page.Name {
			return fmt.Errorf("menu: page route name %q is invalid", page.Name)
		}
		if !strings.HasPrefix(page.Path, "/") {
			return fmt.Errorf("menu: page route %s requires an absolute frontend path", page.Name)
		}
		source := page.Page
		if source == "" {
			source = page.Module
		}
		if (page.Page == "") == (page.Module == "") || !fs.ValidPath(source) || source == "." {
			return fmt.Errorf("menu: page route %s requires one valid page or module source", page.Name)
		}
		if names[page.Name] {
			return fmt.Errorf("menu: page route %s is already registered", page.Name)
		}
		if paths[address(page)] {
			return fmt.Errorf("menu: duplicate frontend path %s", page.Path)
		}
		names[page.Name], paths[address(page)] = true, true
	}
	registry.items = append(registry.items, pages...)
	return nil
}

// RemoveModule removes every page route owned by a module.
func (registry *PageRegistry) RemoveModule(module string) {
	registry.mu.Lock()
	defer registry.mu.Unlock()
	kept := make([]PageRoute, 0, len(registry.items))
	for _, page := range registry.items {
		if page.Owner != module {
			kept = append(kept, page)
		}
	}
	registry.items = kept
}

// Remove withdraws only exact matches for the given page routes.
func (registry *PageRegistry) Remove(pages ...PageRoute) {
	if len(pages) == 0 {
		return
	}
	registry.mu.Lock()
	defer registry.mu.Unlock()
	removed := make(map[PageRoute]bool, len(pages))
	for _, page := range pages {
		removed[page] = true
	}
	registry.items = slices.DeleteFunc(registry.items, func(page PageRoute) bool { return removed[page] })
}

// RemoveNames removes the page routes of one resource, named "<resource>.<action>".
func (registry *PageRegistry) RemoveNames(resource string) {
	registry.mu.Lock()
	defer registry.mu.Unlock()
	kept := make([]PageRoute, 0, len(registry.items))
	for _, page := range registry.items {
		if !strings.HasPrefix(page.Name, resource+".") {
			kept = append(kept, page)
		}
	}
	registry.items = kept
}

// List returns the registered page routes in registration order.
func (registry *PageRegistry) List() []PageRoute {
	registry.mu.RLock()
	defer registry.mu.RUnlock()
	return append([]PageRoute(nil), registry.items...)
}

// Get returns one page route by name.
func (registry *PageRegistry) Get(name string) (PageRoute, bool) {
	registry.mu.RLock()
	defer registry.mu.RUnlock()
	for _, page := range registry.items {
		if page.Name == name {
			return page, true
		}
	}
	return PageRoute{}, false
}
