package aula

import (
	"context"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"

	"github.com/duxweb/aula/menu"
)

var reportSlugPattern = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)
var cmsSlugPattern = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,95}$`)

type publishedPage struct {
	page       menu.PageRoute
	source     map[string]string
	permission string
	parent     string
	sort       int
	inMenu     bool
}

func (kit *Kit) publishedReports(ctx context.Context) ([]publishedPage, error) {
	items := &ReportPublishedPages{}
	if err := kit.Events().Emit(ctx, ReportPagesEvent, items); err != nil {
		return nil, err
	}
	const module = "pages/report/view.js"
	var result []publishedPage
	for _, item := range items.Items {
		if len(item.Slug) > 96 || !reportSlugPattern.MatchString(item.Slug) {
			continue
		}
		parent := item.MenuParent
		if parent == "" {
			parent = "data.reports"
		}
		page := menu.PageRoute{Name: "data.report.published." + item.Slug, Path: "/data/reports/v/" + item.Slug, Module: module, Title: item.Title, Icon: item.Icon, Owner: "data"}
		result = append(result, publishedPage{page: page, source: map[string]string{"module": "/admin/assets/data/" + module}, permission: item.Permission, parent: parent, sort: item.MenuSort, inMenu: true})
	}
	return result, nil
}

func localCMSURL(raw string, prefix string) bool {
	u, err := url.ParseRequestURI(raw)
	return err == nil && !u.IsAbs() && u.Host == "" && strings.HasPrefix(u.Path, prefix) && !strings.Contains(u.Path, "\\") && path.Clean(u.Path) == u.Path
}

func (kit *Kit) publishedCMS(ctx context.Context) ([]publishedPage, error) {
	items := &CMSPublishedPages{}
	if err := kit.Events().Emit(ctx, CMSPagesEvent, items); err != nil {
		return nil, err
	}
	var result []publishedPage
	for _, item := range items.Items {
		if !cmsSlugPattern.MatchString(item.Slug) || !localCMSURL(item.Path, "/data/") || (item.Kind != "collection" && item.Kind != "form" && item.Kind != "singleton") {
			continue
		}
		if (item.SpecURL == "") == (item.ModuleURL == "") {
			continue
		}
		base := "/api/admin/data/specs/" + item.Slug + "/"
		source := map[string]string{"src": item.SpecURL}
		if item.ModuleURL != "" {
			if !localCMSURL(item.ModuleURL, "/admin/assets/") {
				continue
			}
			source = map[string]string{"module": item.ModuleURL}
		} else if !localCMSURL(item.SpecURL, base) {
			continue
		}
		permission := item.Permission
		if permission == "" {
			permission = "data.entry.list"
		}
		if !kit.ReportAllowed(ctx, permission) {
			continue
		}
		page := menu.PageRoute{Name: "data.published." + item.Slug, Path: item.Path, Page: item.SpecURL, Module: item.ModuleURL, Title: item.Title, Icon: item.Icon, Owner: "data"}
		records := page
		records.Name = "data.entries." + item.Slug
		records.Path = "/data/entries/" + item.Slug
		result = append(result, publishedPage{page: records, source: source, permission: permission})
		if item.Unlisted {
			continue
		}
		parent := item.MenuParent
		if parent == "" {
			parent = "data.models"
		}
		result = append(result, publishedPage{page: page, source: source, permission: permission, parent: parent, sort: item.MenuSort, inMenu: true})
		if item.Kind != "singleton" {
			for _, action := range []string{"create", "edit"} {
				formPage := page
				formPage.Name += "." + action
				formPage.Path += "/" + action
				formPage.Page = base + "form.json?route=1"
				if action == "edit" {
					formPage.Path += "/:id"
					formPage.Page += "&mode=admin_edit"
				}
				formPage.Module = ""
				result = append(result, publishedPage{page: formPage, source: map[string]string{"src": formPage.Page}, permission: "data.entry." + action})
			}
		}
	}
	return result, nil
}

func (kit *Kit) manifestPublished(ctx context.Context, nodes []*menu.Node, routes []map[string]any, pages map[string]menu.PageRoute, permissions map[string]string, can func(string) bool) ([]*menu.Node, []map[string]any) {
	var items []publishedPage
	for _, collection := range []func(context.Context) ([]publishedPage, error){kit.publishedReports, kit.publishedCMS} {
		list, err := collection(ctx)
		if err != nil {
			kit.Logger().WarnContext(ctx, "collecting published menu pages", "error", err)
			continue
		}
		items = append(items, list...)
	}
	if len(items) == 0 {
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
			copy := *item
			if copy.Kind == menu.Group {
				groups[copy.Name()] = &copy
				if copy.ID != 0 {
					groups[strconv.FormatUint(copy.ID, 10)] = &copy
				}
			}
			copy.Children = clone(item.Children)
			result = append(result, &copy)
		}
		return result
	}
	nodes = clone(nodes)
	for _, item := range items {
		page := item.page
		if _, exists := pages[page.Name]; exists || paths[page.Path] {
			continue
		}
		if item.permission != "" && (!kit.ReportAllowed(ctx, item.permission) || (can != nil && !can(item.permission))) {
			continue
		}
		pages[page.Name] = page
		paths[page.Path] = true
		permissions[page.Name] = item.permission
		route := map[string]any{"name": page.Name, "path": page.Path, "page": item.source, "menu": map[string]any{"label": page.Title}}
		if item.permission != "" {
			route["access"] = splitPermission(item.permission)
		}
		routes = append(routes, route)
		if !item.inMenu {
			continue
		}
		parent := groups[item.parent]
		if parent == nil {
			parent = groups[page.Owner]
		}
		if parent == nil {
			parent = &menu.Node{Kind: menu.Group, PresetKey: page.Owner, Source: page.Owner, Sort: 700}
			groups[page.Owner] = parent
			nodes = append(nodes, parent)
		}
		parent.Children = append(parent.Children, &menu.Node{Kind: menu.Route, Route: page.Name, Source: page.Owner, Sort: item.sort})
	}
	return nodes, routes
}
