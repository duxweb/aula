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

// Remove deletes one entry, with anything below it.
func (registry *Registry) Remove(alias string) {
	registry.mu.Lock()
	defer registry.mu.Unlock()
	var remove func([]*Item) []*Item
	remove = func(items []*Item) []*Item {
		result := make([]*Item, 0, len(items))
		for _, item := range items {
			if item.Alias == alias {
				continue
			}
			item.ChildItems = remove(item.ChildItems)
			result = append(result, item)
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
// selects the root, unless an entry names its own parent.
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
	// Resolve every target before attaching anything, so a rejected call
	// leaves the registry unchanged.
	targets := make([]*Item, len(clones))
	for index, item := range clones {
		alias := item.ParentAlias
		if alias == "" {
			alias = parent
		}
		item.ParentAlias = ""
		if alias == "" {
			continue
		}
		directory := find(registry.items, alias)
		if directory == nil || directory.Kind != Directory {
			return fmt.Errorf("menu: parent %q is not a registered directory", alias)
		}
		targets[index] = directory
	}
	for index, item := range clones {
		if targets[index] == nil {
			registry.items = append(registry.items, item)
		} else {
			targets[index].ChildItems = append(targets[index].ChildItems, item)
		}
	}
	return nil
}

func find(items []*Item, alias string) *Item {
	for _, item := range items {
		if item.Alias == alias {
			return item
		}
		if found := find(item.ChildItems, alias); found != nil {
			return found
		}
	}
	return nil
}

// Trail returns the item named alias preceded by the directories above it,
// outermost first, or nil when it is not registered.
func (registry *Registry) Trail(alias string) []*Item {
	registry.mu.RLock()
	defer registry.mu.RUnlock()
	var walk func([]*Item, []*Item) []*Item
	walk = func(items, above []*Item) []*Item {
		for _, item := range items {
			trail := append(append([]*Item(nil), above...), item)
			if item.Alias == alias {
				return trail
			}
			if found := walk(item.ChildItems, trail); found != nil {
				return found
			}
		}
		return nil
	}
	trail := walk(registry.items, nil)
	for index, item := range trail {
		clone := *item
		clone.ChildItems = nil
		trail[index] = &clone
	}
	return trail
}

// Items returns a deep copy of all registered menu items.
func (registry *Registry) Items() []*Item {
	registry.mu.RLock()
	defer registry.mu.RUnlock()
	items := cloneItems(registry.items)
	sortItems(items)
	return items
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
	if item.Kind != Directory && item.Kind != PresetKind {
		return fmt.Errorf("menu item %q has invalid type %q", alias, item.Kind)
	}
	if _, exists := seen[alias]; exists {
		return fmt.Errorf("menu item alias %q is already registered", alias)
	}
	seen[alias] = struct{}{}
	if item.Kind != Directory && len(item.ChildItems) > 0 {
		return fmt.Errorf("menu item %q is not a directory and cannot have children", alias)
	}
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
