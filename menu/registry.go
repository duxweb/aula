package menu

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"
	"sync"
)

// ErrInvalidItem indicates a nil menu item was registered.
var ErrInvalidItem = errors.New("menu item cannot be nil")

type entry struct {
	item   *Item
	parent *Item
}

// Registry stores menu definitions contributed by modules.
type Registry struct {
	mu      sync.RWMutex
	items   []*Item
	byAlias map[string]entry
}

// NewRegistry creates an empty menu registry.
func NewRegistry() *Registry { return &Registry{} }

// RemoveModule removes all menu entries owned by a module at any depth.
func (registry *Registry) RemoveModule(module string) {
	registry.remove(func(item *Item) bool { return item.ModuleName == module })
}

// Remove deletes one entry, with anything below it.
func (registry *Registry) Remove(alias string) {
	registry.remove(func(item *Item) bool { return item.Alias == alias })
}

func (registry *Registry) remove(matches func(*Item) bool) {
	registry.mu.Lock()
	defer registry.mu.Unlock()
	var prune func([]*Item, bool) []*Item
	prune = func(items []*Item, removedParent bool) []*Item {
		return slices.DeleteFunc(items, func(item *Item) bool {
			remove := removedParent || matches(item)
			item.ChildItems = prune(item.ChildItems, remove)
			if remove {
				delete(registry.byAlias, item.Alias)
			}
			return remove
		})
	}
	registry.items = prune(registry.items, false)
}

// Add atomically adds menu definitions, rejecting duplicate or invalid names.
func (registry *Registry) Add(items ...*Item) error {
	return registry.AddTo("", items...)
}

// AddTo atomically adds entries to a directory at any depth. An empty parent
// selects the root, unless an entry names its own parent.
func (registry *Registry) AddTo(parent string, items ...*Item) error {
	return registry.AddModuleTo("", parent, items...)
}

// AddModuleTo registers the tree on behalf of module. A nonempty module
// takes ownership of each entry, including nested presets.
func (registry *Registry) AddModuleTo(module, parent string, items ...*Item) error {
	registry.mu.Lock()
	defer registry.mu.Unlock()
	pending := make(map[string]entry)
	roots := make([]entry, 0, len(items))
	var stage func(*Item, *Item) (*Item, error)
	stage = func(item, directory *Item) (*Item, error) {
		if item == nil {
			return nil, ErrInvalidItem
		}
		alias := strings.TrimSpace(item.Alias)
		switch {
		case alias == "":
			return nil, fmt.Errorf("menu item alias is required")
		case alias != item.Alias:
			return nil, fmt.Errorf("menu item alias %q must not have surrounding whitespace", item.Alias)
		case item.Kind != Directory && item.Kind != PresetKind:
			return nil, fmt.Errorf("menu item %q has invalid type %q", alias, item.Kind)
		case registry.byAlias[alias].item != nil || pending[alias].item != nil:
			return nil, fmt.Errorf("menu item alias %q is already registered", alias)
		case item.Kind != Directory && len(item.ChildItems) > 0:
			return nil, fmt.Errorf("menu item %q is not a directory and cannot have children", alias)
		}
		clone := *item
		if module != "" {
			clone.ModuleName = module
		}
		pending[alias] = entry{&clone, directory}
		clone.ChildItems = make([]*Item, len(item.ChildItems))
		for i, child := range item.ChildItems {
			nested, err := stage(child, &clone)
			if err != nil {
				return nil, err
			}
			clone.ChildItems[i] = nested
		}
		return &clone, nil
	}
	for _, item := range items {
		if item == nil {
			return ErrInvalidItem
		}
		alias := item.ParentAlias
		if alias == "" {
			alias = parent
		}
		target := registry.byAlias[alias].item
		if alias != "" && (target == nil || target.Kind != Directory) {
			return fmt.Errorf("menu: parent %q is not a registered directory", alias)
		}
		root, err := stage(item, target)
		if err != nil {
			return err
		}
		root.ParentAlias = ""
		roots = append(roots, entry{root, target})
	}
	if registry.byAlias == nil {
		registry.byAlias = pending
	} else {
		maps.Copy(registry.byAlias, pending)
	}
	for _, root := range roots {
		if root.parent == nil {
			registry.items = append(registry.items, root.item)
		} else {
			root.parent.ChildItems = append(root.parent.ChildItems, root.item)
		}
	}
	return nil
}

// Lookup returns a copy of an entry's metadata, without its children.
func (registry *Registry) Lookup(alias string) (Item, bool) {
	registry.mu.RLock()
	defer registry.mu.RUnlock()
	item := registry.byAlias[alias].item
	if item == nil {
		return Item{}, false
	}
	copy := *item
	copy.ChildItems = nil
	return copy, true
}

// Trail returns the item named alias preceded by the directories above it,
// outermost first, or nil when it is not registered.
func (registry *Registry) Trail(alias string) []*Item {
	registry.mu.RLock()
	defer registry.mu.RUnlock()
	var trail []*Item
	for e := registry.byAlias[alias]; e.item != nil; e = registry.byAlias[e.parent.Alias] {
		clone := *e.item
		clone.ChildItems = nil
		trail = append(trail, &clone)
		if e.parent == nil {
			break
		}
	}
	slices.Reverse(trail)
	return trail
}

// Items returns a deep copy of all registered menu items.
func (registry *Registry) Items() []*Item {
	registry.mu.RLock()
	items := cloneItems(registry.items)
	registry.mu.RUnlock()
	sortItems(items)
	return items
}

func cloneItems(items []*Item) []*Item {
	clones := make([]*Item, len(items))
	for i, item := range items {
		clones[i] = item.Clone()
	}
	return clones
}

func sortItems(items []*Item) {
	sort.SliceStable(items, func(i, j int) bool {
		return items[i].SortOrder < items[j].SortOrder
	})
	for _, item := range items {
		if len(item.ChildItems) > 0 {
			sortItems(item.ChildItems)
		}
	}
}
