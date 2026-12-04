package aula

import (
	"fmt"
	"sort"
	"strings"
	"sync"

	"github.com/duxweb/aula/menu"
	"github.com/duxweb/runa/auth"
	authmiddleware "github.com/duxweb/runa/auth/middleware"
	"github.com/duxweb/runa/core"
	"github.com/duxweb/runa/route"
)

// PermissionResource names a group of permissioned routes for administrators.
type PermissionResource struct {
	Name     string `json:"name"`
	Module   string `json:"module,omitempty"`
	Label    string `json:"label"`
	LabelKey string `json:"label_key,omitempty"`
}

// PermissionNode is one entry of the tree a role editor shows. A leaf's value
// is a permission, which is a route name; other values are prefixed so they
// can never be mistaken for one.
type PermissionNode struct {
	Label    string            `json:"label"`
	Value    string            `json:"value"`
	Children []*PermissionNode `json:"children,omitempty"`
}

// PermissionAction is one permissioned route of a resource.
type PermissionAction struct {
	// Name is the permission, which is the route name.
	Name   string `json:"name"`
	Action string `json:"action"`
	Label  string `json:"label"`
}

type permissionRegistry struct {
	mu        sync.RWMutex
	resources map[string]PermissionResource
}

// Permissions describes the permissions routes define. A permission is a
// route name, "<module>.<resource>.<action>", produced by code; roles store
// those names and menus are shown or hidden by them. Nothing here is stored.
type Permissions struct{ kit *Kit }

// Permissions returns the permission descriptions scoped to the current module.
func (kit *Kit) Permissions() *Permissions { return &Permissions{kit: kit} }

// standardActions are named once, in Aula's own locale files, for every module.
var standardActions = []struct{ name, label string }{
	{"list", "View list"}, {"show", "View details"}, {"create", "Create"}, {"edit", "Edit"},
	{"store", "Save"}, {"delete", "Delete"}, {"batch", "Batch update"}, {"restore", "Restore"},
	{"destroy", "Delete permanently"}, {"export", "Export"}, {"import", "Import"}, {"access", "Access"},
}

// StandardAction reports whether an action is named by Aula's shared
// "aula.action.<action>" translations rather than by its own label key.
func StandardAction(action string) bool {
	for _, item := range standardActions {
		if item.name == action {
			return true
		}
	}
	return false
}

// Resource declares the text shown for a resource's permissions. Resources
// registered with aula.Resource declare themselves through Label; a controller
// that registers routes by hand calls this once per resource.
func (permissions *Permissions) Resource(name, label, labelKey string) error {
	name = strings.Trim(name, ". ")
	if name == "" || label == "" {
		return fmt.Errorf("aula: a permission resource requires a name and a label")
	}
	registry := permissions.kit.permissions
	registry.mu.Lock()
	defer registry.mu.Unlock()
	if _, exists := registry.resources[name]; exists {
		return fmt.Errorf("aula: permission resource %s is already declared", name)
	}
	registry.resources[name] = PermissionResource{Name: name, Module: permissions.kit.module, Label: label, LabelKey: labelKey}
	return nil
}

// Resources returns the declared resources in name order.
func (permissions *Permissions) Resources() []PermissionResource {
	registry := permissions.kit.permissions
	registry.mu.RLock()
	defer registry.mu.RUnlock()
	items := make([]PermissionResource, 0, len(registry.resources))
	for _, item := range registry.resources {
		items = append(items, item)
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Name < items[j].Name })
	return items
}

func (registry *permissionRegistry) removeModule(module string) {
	registry.mu.Lock()
	defer registry.mu.Unlock()
	for name, item := range registry.resources {
		if item.Module == module {
			delete(registry.resources, name)
		}
	}
}

// permission is one permissioned route with its place in the tree.
type permission struct {
	id, module, resource, action string
	summary, labelKey            string
}

// Permission describes one permissioned route for tooling and module checks.
type Permission struct {
	// Name is the permission, which is the route name.
	Name     string
	Module   string
	Resource string
	Action   string
	LabelKey string
	Summary  string
}

// List returns every permission with the resource and action it belongs to.
func (permissions *Permissions) List() []Permission {
	all := permissions.all()
	items := make([]Permission, len(all))
	for index, item := range all {
		items[index] = Permission{Name: item.id, Module: item.module, Resource: item.resource, Action: item.action, LabelKey: item.labelKey, Summary: item.summary}
	}
	return items
}

func (permissions *Permissions) all() []permission {
	infos := authmiddleware.PermissionInfo(permissions.kit.routes.Routes())
	items := make([]permission, 0, len(infos))
	seen := map[string]bool{}
	for _, info := range infos {
		if info.ID == "" || seen[info.ID] {
			continue
		}
		seen[info.ID] = true
		module := core.Cast[string](info.Meta["module"])
		if module == "" {
			module = strings.Split(info.ID, ".")[0]
		}
		// The installer exists only until installation completes.
		if module == "install" {
			continue
		}
		item := permission{id: info.ID, module: module, summary: info.Label, labelKey: core.Cast[string](info.Meta["labelKey"])}
		item.resource, item.action = splitResource(info.ID, module)
		items = append(items, item)
	}
	return items
}

// splitResource separates a permission into its resource and action. A name
// with no resource segment, such as "knowledge.search", is its own resource
// with the single action "access".
func splitResource(id, module string) (resource, action string) {
	resource = auth.GroupName(id)
	if resource == "" || resource == module {
		return id, "access"
	}
	return resource, auth.ShortName(id)
}

// Names returns every permission a role may hold.
func (permissions *Permissions) Names() map[string]bool {
	names := map[string]bool{}
	for _, item := range permissions.all() {
		names[item.id] = true
	}
	return names
}

// Normalize keeps the registered permissions among values, without
// duplicates, and adds a resource's list permission whenever another of its
// actions is granted: an administrator who may edit records must be able to
// open their list. Names left behind by a removed plugin are dropped.
func (permissions *Permissions) Normalize(values []string) []string {
	all := permissions.all()
	known := make(map[string]permission, len(all))
	for _, item := range all {
		known[item.id] = item
	}
	result := make([]string, 0, len(values))
	seen := map[string]bool{}
	add := func(id string) {
		if _, ok := known[id]; ok && !seen[id] {
			seen[id] = true
			result = append(result, id)
		}
	}
	for _, value := range values {
		item, ok := known[value]
		if !ok {
			continue
		}
		if item.action != "list" && item.action != "access" {
			add(item.resource + ".list")
		}
		add(value)
	}
	return result
}

// Actions returns the permissions of the resource a permission belongs to,
// in the order a role editor lists them.
func (permissions *Permissions) Actions(name string, translate Translate) []PermissionAction {
	all := permissions.all()
	resource := ""
	for _, item := range all {
		if item.id == name || item.resource == name {
			resource = item.resource
			break
		}
	}
	if resource == "" {
		return []PermissionAction{}
	}
	actions := []PermissionAction{}
	for _, item := range all {
		if item.resource == resource {
			actions = append(actions, PermissionAction{Name: item.id, Action: item.action, Label: actionLabel(item, translate)})
		}
	}
	sortActions(actions)
	return actions
}

func sortActions(actions []PermissionAction) {
	rank := func(action string) int {
		for index, item := range standardActions {
			if item.name == action {
				return index
			}
		}
		return len(standardActions)
	}
	sort.SliceStable(actions, func(i, j int) bool {
		if left, right := rank(actions[i].Action), rank(actions[j].Action); left != right {
			return left < right
		}
		return actions[i].Name < actions[j].Name
	})
}

// actionLabel names an action: the route's own label key, then the shared
// name of a standard action, then the route summary, then the action itself.
func actionLabel(item permission, translate Translate) string {
	if item.labelKey != "" {
		if text := translate(item.labelKey, ""); text != "" {
			return text
		}
	}
	for _, standard := range standardActions {
		if standard.name == item.action {
			return translate("aula.action."+item.action, standard.label)
		}
	}
	if item.summary != "" {
		return item.summary
	}
	return item.action
}

// Tree returns the permission tree in the requester's language.
func (permissions *Permissions) Tree(ctx *route.Context) []*PermissionNode {
	return permissions.TreeFor(permissions.kit.Translator(ctx))
}

// TreeFor returns the permissions as module → group → resource → action.
// Groups follow the preset menu declarations in code, not the stored menu, so
// an administrator who moves or deletes a menu does not reshape the tree. A
// resource outside every preset group is listed under "Other"; a module with
// no groups lists its resources directly.
func (permissions *Permissions) TreeFor(translate Translate) []*PermissionNode {
	kit := permissions.kit
	registry := kit.permissions
	registry.mu.RLock()
	declared := make(map[string]PermissionResource, len(registry.resources))
	for name, item := range registry.resources {
		declared[name] = item
	}
	registry.mu.RUnlock()

	// Preset declarations give modules and groups their titles and order.
	type place struct {
		group *menu.Item
		order int
	}
	places := map[string]place{}
	moduleDirs := map[string]*menu.Item{}
	order := map[string]int{}
	position := 0
	var walk func(items []*menu.Item, group *menu.Item, depth int)
	walk = func(items []*menu.Item, group *menu.Item, depth int) {
		for _, item := range items {
			position++
			order[item.Alias] = position
			if item.Kind == menu.Directory {
				next := group
				switch depth {
				case 0:
					if moduleDirs[item.ModuleName] == nil {
						moduleDirs[item.ModuleName] = item
					}
				case 1:
					next = item
				}
				walk(item.ChildItems, next, depth+1)
				continue
			}
			module := item.ModuleName
			if module == "" {
				module = strings.Split(item.Alias, ".")[0]
			}
			resource, _ := splitResource(item.Alias, module)
			// A resource's list entry decides its place when it has several pages.
			if _, exists := places[resource]; !exists || strings.HasSuffix(item.Alias, ".list") {
				places[resource] = place{group: group, order: position}
			}
		}
	}
	walk(kit.menus.Items(), nil, 0)

	type resourceNode struct {
		node  *PermissionNode
		order int
		name  string
	}
	type groupNode struct {
		node      *PermissionNode
		order     int
		resources []*resourceNode
	}
	type moduleNode struct {
		node   *PermissionNode
		order  int
		name   string
		groups []*groupNode
		other  *groupNode
	}
	modules := map[string]*moduleNode{}
	groups := map[string]*groupNode{}
	resources := map[string]*resourceNode{}
	actions := map[string][]PermissionAction{}
	for _, item := range permissions.all() {
		module := modules[item.module]
		if module == nil {
			label, rank := translate(item.module+".title", item.module), len(order)+1
			if directory := moduleDirs[item.module]; directory != nil {
				label, rank = translate(directory.TitleKey, directory.Title), order[directory.Alias]
			}
			module = &moduleNode{node: &PermissionNode{Label: label, Value: "@module:" + item.module}, order: rank, name: item.module}
			modules[item.module] = module
		}
		key := item.module + ":" + item.resource
		resource := resources[key]
		if resource == nil {
			label := item.resource
			if definition, ok := declared[item.resource]; ok {
				label = translate(definition.LabelKey, definition.Label)
			} else if page, ok := kit.pages.Get(item.resource + ".list"); ok && page.Title != "" {
				label = translate(page.TitleKey, page.Title)
			}
			spot, placed := places[item.resource]
			resource = &resourceNode{node: &PermissionNode{Label: label, Value: "@resource:" + key}, order: len(order) + 1, name: item.resource}
			var group *groupNode
			if placed {
				resource.order = spot.order
			}
			if placed && spot.group != nil {
				groupKey := item.module + ":" + spot.group.Alias
				group = groups[groupKey]
				if group == nil {
					group = &groupNode{node: &PermissionNode{Label: translate(spot.group.TitleKey, spot.group.Title), Value: "@group:" + groupKey}, order: order[spot.group.Alias]}
					groups[groupKey] = group
					module.groups = append(module.groups, group)
				}
			} else {
				if module.other == nil {
					module.other = &groupNode{node: &PermissionNode{Label: translate("aula.permission.other", "Other"), Value: "@group:" + item.module + ":@other"}}
				}
				group = module.other
			}
			group.resources = append(group.resources, resource)
			resources[key] = resource
		}
		actions[key] = append(actions[key], PermissionAction{Name: item.id, Action: item.action, Label: actionLabel(item, translate)})
	}

	result := make([]*moduleNode, 0, len(modules))
	for _, module := range modules {
		result = append(result, module)
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].order != result[j].order {
			return result[i].order < result[j].order
		}
		return result[i].name < result[j].name
	})
	tree := make([]*PermissionNode, 0, len(result))
	for _, module := range result {
		fill := func(group *groupNode) []*PermissionNode {
			sort.Slice(group.resources, func(i, j int) bool {
				if group.resources[i].order != group.resources[j].order {
					return group.resources[i].order < group.resources[j].order
				}
				return group.resources[i].name < group.resources[j].name
			})
			nodes := make([]*PermissionNode, 0, len(group.resources))
			for _, resource := range group.resources {
				list := actions[module.name+":"+resource.name]
				sortActions(list)
				for _, action := range list {
					resource.node.Children = append(resource.node.Children, &PermissionNode{Label: action.Label, Value: action.Name})
				}
				nodes = append(nodes, resource.node)
			}
			return nodes
		}
		sort.Slice(module.groups, func(i, j int) bool { return module.groups[i].order < module.groups[j].order })
		for _, group := range module.groups {
			group.node.Children = fill(group)
			module.node.Children = append(module.node.Children, group.node)
		}
		if module.other != nil {
			if len(module.groups) == 0 {
				module.node.Children = fill(module.other)
			} else {
				module.other.node.Children = fill(module.other)
				module.node.Children = append(module.node.Children, module.other.node)
			}
		}
		tree = append(tree, module.node)
	}
	return tree
}
