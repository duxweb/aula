package aula

import "github.com/duxweb/aula/menu"

// PageRoute is a frontend page registered by a module. Its name is the
// permission it requires when an API route has the same name.
type PageRoute = menu.PageRoute

// ModulePages registers page routes for the current module.
type ModulePages struct {
	registry *menu.PageRegistry
	module   string
}

// Pages returns the page route registry scoped to the current module. Routes
// come only from here; a menu points at a route by name and never defines one.
func (kit *Kit) Pages() *ModulePages {
	return &ModulePages{registry: kit.pages, module: kit.module}
}

// PageRegistry returns the shared page route registry.
func (kit *Kit) PageRegistry() *menu.PageRegistry { return kit.pages }

// Add registers page routes whose sources live in the current module's assets.
func (pages *ModulePages) Add(routes ...PageRoute) error {
	owned := make([]PageRoute, len(routes))
	for index, route := range routes {
		if route.Owner == "" {
			route.Owner = pages.module
		}
		owned[index] = route
	}
	return pages.registry.Add(owned...)
}
