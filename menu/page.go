package menu

import (
	"fmt"
	"io/fs"
	"regexp"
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
	// Permission overrides Name as the permission ID gating this page in the
	// frontend manifest when the page has no matching API route of the same name.
	Permission string `json:"permission,omitempty"`
	// Owner is the module whose assets hold the source.
	Owner string `json:"owner,omitempty"`
}

var braceParam = regexp.MustCompile(`^\{[\w-]+\}$`)
var routerParam = regexp.MustCompile(`/:[\w-]+`)

// FrontendPath translates Go-style route parameters to Lumi's React Router
// syntax. The original declaration is kept for lookups and exact removal.
func (page PageRoute) FrontendPath() string {
	if !strings.Contains(page.Path, "{") {
		return page.Path
	}
	parts := strings.Split(page.Path, "/")
	for i, part := range parts {
		if braceParam.MatchString(part) {
			parts[i] = ":" + part[1:len(part)-1]
		}
	}
	return strings.Join(parts, "/")
}

// HasParams reports whether the address needs values a menu cannot supply.
func (page PageRoute) HasParams() bool {
	path := page.FrontendPath()
	return routerParam.MatchString(path) || strings.HasSuffix(path, "/*")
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
	if len(pages) == 0 {
		return nil
	}
	names, paths := map[string]bool{}, map[string]bool{}
	// The installer's pages are served alone, before installation completes,
	// so its addresses never meet the application's.
	address := func(page PageRoute) string {
		// Parameter names, case and trailing slashes don't distinguish matches.
		path := strings.TrimRight(strings.ToLower(routerParam.ReplaceAllString(page.FrontendPath(), "/:")), "/")
		if page.Owner == "install" {
			return "install:" + path
		}
		return path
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
	registry.remove(func(page PageRoute) bool { return page.Owner == module })
}

// Remove withdraws only exact matches for the given page routes.
func (registry *PageRegistry) Remove(pages ...PageRoute) {
	if len(pages) == 0 {
		return
	}
	removed := make(map[PageRoute]bool, len(pages))
	for _, page := range pages {
		removed[page] = true
	}
	registry.remove(func(page PageRoute) bool { return removed[page] })
}

// RemoveNames removes the page routes of one resource, named "<resource>.<action>".
func (registry *PageRegistry) RemoveNames(resource string) {
	registry.remove(func(page PageRoute) bool { return strings.HasPrefix(page.Name, resource+".") })
}

func (registry *PageRegistry) remove(matches func(PageRoute) bool) {
	registry.mu.Lock()
	defer registry.mu.Unlock()
	registry.items = slices.DeleteFunc(registry.items, matches)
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
