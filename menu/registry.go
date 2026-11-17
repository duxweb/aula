package menu

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
)

// ErrInvalidItem indicates a nil menu item was registered.
var ErrInvalidItem = errors.New("menu item cannot be nil")

// Registry stores menu definitions contributed by modules.
type Registry struct {
	mu    sync.RWMutex
	items []*Item
}

// NewRegistry creates an empty menu registry.
func NewRegistry() *Registry { return &Registry{} }

// RemoveModule removes all menu entries owned by a module at any depth.
func (registry *Registry) RemoveModule(module string) {
	registry.mu.Lock()
	defer registry.mu.Unlock()
	var remove func([]*Item) []*Item
	remove = func(items []*Item) []*Item {
		result := make([]*Item, 0, len(items))
		for _, item := range items {
			if item.ModuleName == module {
				continue
			}
			clone := item.Clone()
			clone.ChildItems = remove(clone.ChildItems)
			result = append(result, clone)
		}
		return result
	}
	registry.items = remove(registry.items)
}

// Add atomically adds menu definitions, rejecting duplicate or invalid names.
func (registry *Registry) Add(items ...*Item) error {
	return registry.AddTo("", items...)
}

// AddTo atomically adds entries to a directory at any depth. An empty parent
// selects the root, preserving the same validation as Add.
func (registry *Registry) AddTo(parent string, items ...*Item) error {
	clones := make([]*Item, 0, len(items))
	for _, item := range items {
		if item == nil {
			return ErrInvalidItem
		}
		clones = append(clones, item.Clone())
	}

	registry.mu.Lock()
	defer registry.mu.Unlock()
	seen := make(map[string]struct{})
	for _, item := range registry.items {
		if err := collectNames(item, seen); err != nil {
			return err
		}
	}
	for _, item := range clones {
		if err := collectNames(item, seen); err != nil {
			return err
		}
	}
	if parent == "" {
		registry.items = append(registry.items, clones...)
		return nil
	}
	var find func([]*Item) *Item
	find = func(items []*Item) *Item {
		for _, item := range items {
			if item.Alias == parent {
				return item
			}
			if found := find(item.ChildItems); found != nil {
				return found
			}
		}
		return nil
	}
	directory := find(registry.items)
	if directory == nil || directory.Kind != Directory {
		return fmt.Errorf("menu: parent %q is not a registered directory", parent)
	}
	directory.ChildItems = append(directory.ChildItems, clones...)
	return nil
}

// Items returns a deep copy of all registered menu items.
func (registry *Registry) Items() []*Item {
	registry.mu.RLock()
	defer registry.mu.RUnlock()
	items := cloneItems(registry.items)
	sortItems(items)
	return items
}

// VisibleForRoutes filters items whose aliases exactly match route names using
// the caller's permission check. Other menu items do not require a route permission.
func (registry *Registry) VisibleForRoutes(routeNames map[string]struct{}, can func(string) bool) []*Item {
	return VisibleItems(registry.Items(), routeNames, can)
}

// VisibleItems filters a menu snapshot by exact registered route names.
func VisibleItems(items []*Item, routeNames map[string]struct{}, can func(string) bool) []*Item {
	items = cloneItems(items)
	visible := make([]*Item, 0, len(items))
	for _, item := range items {
		if item := filter(item, routeNames, can); item != nil {
			visible = append(visible, item)
		}
	}
	sortItems(visible)
	return visible
}

func filter(item *Item, routeNames map[string]struct{}, can func(string) bool) *Item {
	if _, isRoute := routeNames[item.Alias]; isRoute && can != nil && !can(item.Alias) {
		return nil
	}
	children := make([]*Item, 0, len(item.ChildItems))
	for _, child := range item.ChildItems {
		if child := filter(child, routeNames, can); child != nil {
			children = append(children, child)
		}
	}
	item.ChildItems = children
	if item.Kind == Directory && len(children) == 0 {
		return nil
	}
	return item
}

func collectNames(item *Item, seen map[string]struct{}) error {
	if item == nil {
		return ErrInvalidItem
	}
	alias := strings.TrimSpace(item.Alias)
	if alias == "" {
		return fmt.Errorf("menu item alias is required")
	}
	if alias != item.Alias {
		return fmt.Errorf("menu item alias %q must not have surrounding whitespace", item.Alias)
	}
	if item.Kind != Directory && item.Kind != PageKind && item.Kind != ModuleKind {
		return fmt.Errorf("menu item %q has invalid type %q", alias, item.Kind)
	}
	if _, exists := seen[alias]; exists {
		return fmt.Errorf("menu item alias %q is already registered", alias)
	}
	seen[alias] = struct{}{}
	for _, child := range item.ChildItems {
		if child == nil {
			return fmt.Errorf("menu item %q has a nil child", alias)
		}
		if err := collectNames(child, seen); err != nil {
			return err
		}
	}
	return nil
}

func cloneItems(items []*Item) []*Item {
	clones := make([]*Item, 0, len(items))
	for _, item := range items {
		clones = append(clones, item.Clone())
	}
	return clones
}

func sortItems(items []*Item) {
	sort.SliceStable(items, func(i, j int) bool {
		return items[i].SortOrder < items[j].SortOrder
	})
	for _, item := range items {
		sortItems(item.ChildItems)
	}
}
