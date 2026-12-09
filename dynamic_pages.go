package aula

import (
	"context"
	"net/url"
	"path"
	"strconv"
	"strings"

	"github.com/duxweb/aula/menu"
	"github.com/duxweb/runa/event"
)

// DynamicPagesEvent collects runtime-generated admin pages and optional menu entries
// contributed by modules or process plugins for the current Admin Manifest.
const DynamicPagesEvent = "aula.pages.dynamic"

// DynamicPage describes one runtime-generated admin page mounted into the manifest.
// Exactly one of SpecURL or ModuleURL must be set, and all paths must be safe local paths.
type DynamicPage struct {
	Name       string `json:"name"`
	Path       string `json:"path"`
	Title      string `json:"title"`
	Icon       string `json:"icon,omitempty"`
	Owner      string `json:"owner,omitempty"`
	SpecURL    string `json:"spec_url,omitempty"`
	ModuleURL  string `json:"module_url,omitempty"`
	Permission string `json:"permission,omitempty"`
	InMenu     bool   `json:"in_menu,omitempty"`
	MenuParent string `json:"menu_parent,omitempty"`
	MenuSort   int    `json:"menu_sort,omitempty"`
}

// DynamicPages is the event payload modules append their dynamic pages to.
type DynamicPages struct {
	Items []DynamicPage `json:"items"`
}

// AddDynamicPages registers a listener on DynamicPagesEvent that contributes dynamic
// admin pages and optional menu entries. Items with an empty Owner inherit kit.ModuleName().
func (kit *Kit) AddDynamicPages(listenerName string, build func(ctx context.Context) ([]DynamicPage, error)) {
	if kit == nil || build == nil {
		return
	}
	owner := kit.module
	opts := []event.ListenerOption{}
	if name := strings.TrimSpace(listenerName); name != "" {
		opts = append(opts, event.ListenerName(name))
	}
	kit.Events().On(DynamicPagesEvent, func(ctx context.Context, payload *event.EventOf[*DynamicPages]) error {
		if payload.Payload == nil {
			return nil
		}
		items, err := build(ctx)
		if err != nil {
			return err
		}
		for i := range items {
			if strings.TrimSpace(items[i].Owner) == "" {
				items[i].Owner = owner
			}
		}
		payload.Payload.Items = append(payload.Payload.Items, items...)
		return nil
	}, opts...)
}

func isSafeLocalPath(raw string) bool {
	if raw == "" || strings.Contains(raw, "\\") {
		return false
	}
	u, err := url.ParseRequestURI(raw)
	if err != nil || u.IsAbs() || u.Host != "" {
		return false
	}
	if !strings.HasPrefix(u.Path, "/") || strings.Contains(u.Path, "..") {
		return false
	}
	return path.Clean(u.Path) == u.Path
}

func (kit *Kit) manifestPublished(ctx context.Context, nodes []*menu.Node, routes []map[string]any, pages map[string]menu.PageRoute, permissions map[string]string, can func(string) bool) ([]*menu.Node, []map[string]any) {
	collected := &DynamicPages{}
	if err := kit.Events().Emit(ctx, DynamicPagesEvent, collected); err != nil {
		kit.Logger().WarnContext(ctx, "collecting dynamic menu pages", "error", err)
		return nodes, routes
	}
	if len(collected.Items) == 0 {
		return nodes, routes
	}

	paths := make(map[string]bool, len(pages))
	for _, page := range pages {
		paths[page.Path] = true
	}
	groups := map[string]*menu.Node{}
	var clone func([]*menu.Node) []*menu.Node
	clone = func(items []*menu.Node) []*menu.Node {
		result := make([]*menu.Node, 0, len(items))
		for _, item := range items {
			if item == nil {
				continue
			}
			copied := *item
			if copied.Kind == menu.Group {
				groups[copied.Name()] = &copied
				if copied.ID != 0 {
					groups[strconv.FormatUint(copied.ID, 10)] = &copied
				}
			}
			copied.Children = clone(item.Children)
			result = append(result, &copied)
		}
		return result
	}
	nodes = clone(nodes)

	for _, item := range collected.Items {
		name := strings.TrimSpace(item.Name)
		if name == "" || !isSafeLocalPath(item.Path) {
			continue
		}
		hasSpec := item.SpecURL != ""
		hasMod := item.ModuleURL != ""
		if hasSpec == hasMod {
			continue
		}
		var source map[string]string
		if hasSpec {
			if !isSafeLocalPath(item.SpecURL) {
				continue
			}
			source = map[string]string{"src": item.SpecURL}
		} else {
			if !isSafeLocalPath(item.ModuleURL) {
				continue
			}
			source = map[string]string{"module": item.ModuleURL}
		}
		if _, exists := pages[name]; exists || paths[item.Path] {
			continue
		}
		if item.Permission != "" && (!kit.ReportAllowed(ctx, item.Permission) || (can != nil && !can(item.Permission))) {
			continue
		}
		owner := strings.TrimSpace(item.Owner)
		if owner == "" {
			owner = "dynamic"
		}
		page := menu.PageRoute{
			Name:   name,
			Path:   item.Path,
			Page:   item.SpecURL,
			Module: item.ModuleURL,
			Title:  item.Title,
			Icon:   item.Icon,
			Owner:  owner,
		}
		pages[page.Name] = page
		paths[page.Path] = true
		permissions[page.Name] = item.Permission
		entry := map[string]any{
			"name": page.Name,
			"path": page.Path,
			"page": source,
			"menu": map[string]any{"label": page.Title},
		}
		if item.Permission != "" {
			entry["access"] = splitPermission(item.Permission)
		}
		routes = append(routes, entry)
		if !item.InMenu {
			continue
		}
		parent := groups[item.MenuParent]
		if parent == nil {
			parent = groups[owner]
		}
		if parent == nil {
			parent = &menu.Node{Kind: menu.Group, PresetKey: owner, Source: owner, Sort: 700}
			groups[owner] = parent
			nodes = append(nodes, parent)
		}
		parent.Children = append(parent.Children, &menu.Node{
			Kind:   menu.Route,
			Route:  page.Name,
			Source: owner,
			Sort:   item.MenuSort,
		})
	}
	return nodes, routes
}
