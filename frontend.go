package aula

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/duxweb/aula/menu"
	"github.com/duxweb/aula/setup"
	"github.com/duxweb/runa/auth"
	authmiddleware "github.com/duxweb/runa/auth/middleware"
	"github.com/duxweb/runa/route"
)

// MenuOverrides is handled by the system module to return saved menu edits.
var MenuOverrides = RequestOf[struct{}, []menu.Override]("aula.menu.overrides")

// FrontendConfig configures the Lumi admin entry point.
type FrontendConfig struct {
	ID     string
	Title  string
	Public fs.FS

	// Base contains a complete Lumi build, rooted at lumi-admin.js and
	// lumi-admin.css. Nil selects Aula's embedded build. A custom build is
	// served on its own, without falling back to files from the embedded build.
	Base fs.FS

	// BaseURL is the URL prefix for the build. A root-relative path mounts Base
	// there; an absolute HTTP(S) URL loads an externally hosted build instead.
	// It defaults to /admin/lumi and is independent of the /admin page routes.
	BaseURL string
	Auth    map[string]any
	I18n    map[string]any
	Theme   any
	App     map[string]any
}

// Frontend mounts config, manifest, module assets, and SPA routes under /admin.
// The Lumi build is served at BaseURL, which may use a separate path or host.
func (app *App) Frontend(config FrontendConfig) *App {
	if app.frontendSet {
		return app
	}
	app.frontendSet = true
	app.Welcome()
	if config.ID == "" {
		config.ID = "aula"
	}
	if config.Title == "" {
		config.Title = "Aula"
	}
	app.frontend = &config
	if err := config.normalizeBase(); err != nil {
		app.frontendErr = err
		return app
	}
	group := app.kit.routes.Group("/admin").SkipDoc()
	group.Get("/config.json", func(ctx *route.Context) error {
		ctx.Response().Header().Set("Cache-Control", "no-store")
		ctx.Response().Header().Set("Vary", "Authorization, Cookie, Accept-Language")
		return ctx.JSON(app.frontendConfig(ctx.Context(), ctx.Request().Header.Get("Accept-Language")))
	})
	group.Get("/manifest.json", func(ctx *route.Context) error {
		ctx.Response().Header().Set("Cache-Control", "no-store")
		ctx.Response().Header().Set("Vary", "Authorization, Cookie")
		overrides, err := Request(ctx.Context(), app.kit, MenuOverrides, struct{}{})
		if err != nil && !errors.Is(err, ErrNoHandler) {
			return err
		}
		info, _ := ctx.Locals("runa.auth").(*auth.Info)
		document, err := app.kit.Manifest(config, overrides, func(permission string) bool {
			return app.kit.auth.Checker().Check(ctx, info, permission) == nil
		})
		if err != nil {
			return err
		}
		if title := strings.TrimSpace(app.branding(ctx.Context())["site.title"]); title != "" {
			if appConfig, ok := document["app"].(map[string]any); ok {
				appConfig["title"] = title
			}
		}
		return ctx.JSON(document)
	}).Use(func(next route.Handler) route.Handler {
		return func(ctx *route.Context) error {
			if app.kit.setup != nil {
				state, err := app.kit.setup.State()
				if err != nil {
					return err
				}
				if state != setup.Ready {
					return next(ctx)
				}
			}
			return authmiddleware.Use()(next)(ctx)
		}
	})
	group.Get("/i18n/{locale}", func(ctx *route.Context) error {
		locale := ctx.Param[string]("locale")
		messages, err := app.kit.assets.Messages(locale)
		if err != nil {
			return ctx.Error(http.StatusNotFound, "Locale not found")
		}
		ctx.Response().Header().Set("Cache-Control", "public, max-age=300")
		return ctx.JSON(messages)
	}).SkipDoc().SkipAuth().SkipPermission()
	group.Get("/uploads/{file...}", func(ctx *route.Context) error {
		name := ctx.Param[string]("file")
		if !fs.ValidPath(name) || name == "." {
			return ctx.Error(http.StatusNotFound, "File not found")
		}
		disk, err := app.kit.storage.Of("public")
		if err != nil {
			return err
		}
		reader, _, err := disk.Get(ctx.Context(), "uploads/"+name)
		if err != nil {
			return ctx.Error(http.StatusNotFound, "File not found")
		}
		defer reader.Close()
		data, err := io.ReadAll(io.LimitReader(reader, 10<<20+1))
		if err != nil {
			return err
		}
		if len(data) > 10<<20 {
			return ctx.Error(http.StatusRequestEntityTooLarge, "File is too large")
		}
		contentType := http.DetectContentType(data)
		inline := contentType == "image/png" || contentType == "image/jpeg" || contentType == "image/gif" || contentType == "image/webp"
		if !inline {
			contentType = "application/octet-stream"
			ctx.Response().Header().Set("Content-Disposition", "attachment")
		}
		ctx.Response().Header().Set("Content-Type", contentType)
		ctx.Response().Header().Set("X-Content-Type-Options", "nosniff")
		ctx.Response().Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		http.ServeContent(ctx.Response(), ctx.Request(), path.Base(name), time.Time{}, bytes.NewReader(data))
		return nil
	}).SkipDoc().SkipAuth().SkipPermission()
	group.Get("/assets/{module}/{file...}", func(ctx *route.Context) error {
		module, name := ctx.Param[string]("module"), ctx.Param[string]("file")
		if !fs.ValidPath(module) || strings.Contains(module, "/") || !fs.ValidPath(name) || name == "." {
			return ctx.Error(http.StatusNotFound, "Asset not found")
		}
		if config.Public != nil && serveAsset(ctx, config.Public, "admin/assets/"+module+"/"+name) {
			return nil
		}
		file, err := app.kit.assets.Open(module, name)
		if err != nil {
			return ctx.Error(http.StatusNotFound, "Asset not found")
		}
		defer file.Close()
		data, err := io.ReadAll(file)
		if err != nil {
			return err
		}
		http.ServeContent(ctx.Response(), ctx.Request(), path.Base(name), time.Time{}, bytes.NewReader(data))
		return nil
	})
	if config.Base != nil {
		app.kit.routes.Group(config.BaseURL).SkipDoc().Get("/{file...}", func(ctx *route.Context) error {
			ctx.Response().Header().Set("Cache-Control", "no-cache")
			if serveAsset(ctx, config.Base, ctx.Param[string]("file")) {
				return nil
			}
			return ctx.Error(http.StatusNotFound, "Lumi base asset not found")
		})
	}
	group.Get("/{page...}", func(ctx *route.Context) error {
		name := ctx.Param[string]("page")
		if config.Public != nil && fs.ValidPath(name) && name != "." && serveAsset(ctx, config.Public, "admin/"+name) {
			return nil
		}
		if strings.HasPrefix(name, "assets/") || strings.HasPrefix(name, "lumi/") || path.Ext(name) != "" {
			return ctx.Error(http.StatusNotFound, "Page not found")
		}
		ctx.Response().Header().Set("Content-Type", "text/html; charset=utf-8")
		ctx.Response().Header().Set("Cache-Control", "no-cache")
		return adminTemplate.Execute(ctx.Response(), map[string]string{"Title": config.Title, "BaseURL": config.BaseURL})
	})
	return app
}

func (app *App) frontendConfig(ctx context.Context, acceptLanguage ...string) map[string]any {
	config := app.frontend
	locales := app.kit.assets.Locales()
	authConfig := config.Auth
	if authConfig == nil {
		authConfig = map[string]any{"mode": "bearer", "endpoints": map[string]string{"login": "/login", "logout": "/logout", "me": "/me"}}
	}
	document := map[string]any{
		"basename": "/admin",
		"data":     map[string]any{"url": "/api/admin"},
		"auth":     authConfig,
		"access":   map[string]string{"separator": "."},
		"panels":   map[string]any{"manifest": "/admin/manifest.json", "manifestAuth": "protected"},
		"modules":  app.kit.assets.ExtensionURLs("/admin/assets"),
	}
	ready := true
	if app.kit.setup != nil {
		state, err := app.kit.setup.State()
		if err == nil && state != setup.Ready {
			ready = false
			document["panels"] = map[string]any{"manifest": "/admin/manifest.json", "manifestAuth": "public"}
		}
	}
	if ready {
		if login := app.loginConfig(ctx); len(login) > 0 {
			document["panels"].(map[string]any)["login"] = login
		}
	}
	header := ""
	if len(acceptLanguage) > 0 {
		header = acceptLanguage[0]
	}
	defaultLocale := app.kit.Locale(header)
	i18n := map[string]any{"locale": defaultLocale, "fallbackLocale": "en-US"}
	if len(locales) > 0 {
		translations := make(map[string]any, len(locales))
		for _, locale := range locales {
			translations[locale] = "/admin/i18n/" + url.PathEscape(locale)
		}
		i18n["translations"] = translations
	}
	for key, value := range config.I18n {
		i18n[key] = value
	}
	document["i18n"] = i18n
	if config.Theme != nil {
		document["theme"] = config.Theme
	}
	return document
}

// Saved settings that brand the admin. The system module owns and edits them;
// without it, or before installation, the configured defaults stay.
var brandingSettings = []string{"site.title", "site.copyright", "login.badge", "login.hero_title", "login.hero_description"}

// loginConfig maps the saved branding onto Lumi's sign-in page options.
func (app *App) loginConfig(ctx context.Context) map[string]any {
	values := app.branding(ctx)
	login := map[string]any{}
	for key, field := range map[string]string{"site.title": "title", "site.copyright": "copyright", "login.badge": "badge", "login.hero_title": "heroTitle", "login.hero_description": "heroDescription"} {
		if value := strings.TrimSpace(values[key]); value != "" {
			login[field] = value
		}
	}
	return login
}

func localeLabel(locale string) string {
	switch locale {
	case "en-US":
		return "English"
	case "zh-CN":
		return "Chinese (Simplified)"
	default:
		return locale
	}
}

// Manifest builds the current permission-filtered Lumi routes and navigation tree.
func (kit *Kit) Manifest(config FrontendConfig, overrides []menu.Override, can func(string) bool) (map[string]any, error) {
	routeNames := make(map[string]struct{})
	for _, permission := range authmiddleware.PermissionInfo(kit.routes.Routes()) {
		if permission.ID != "" {
			routeNames[permission.ID] = struct{}{}
		}
	}
	items := menu.ApplyOverrides(kit.menus.Items(), overrides)
	publicRoutes := false
	if kit.setup != nil {
		state, err := kit.setup.State()
		if err != nil {
			return nil, err
		}
		if state != setup.Ready {
			publicRoutes = true
			items = filterModuleMenus(items, "install")
		} else {
			items = excludeModuleMenus(items, "install")
		}
	}
	items = menu.VisibleItems(items, routeNames, can)
	routes := make([]map[string]any, 0)
	paths := make(map[string]bool)
	var build func([]*menu.Item) ([]map[string]any, error)
	build = func(items []*menu.Item) ([]map[string]any, error) {
		navigation := make([]map[string]any, 0, len(items))
		for _, item := range items {
			entry := map[string]any{"name": item.Alias, "label": item.Title, "type": "page", "order": item.SortOrder}
			if item.TitleKey != "" {
				entry["labelKey"] = item.TitleKey
			}
			if item.IconName != "" {
				entry["icon"] = item.IconName
			}
			if item.Kind == menu.Directory {
				entry["type"] = "directory"
				children, err := build(item.ChildItems)
				if err != nil {
					return nil, err
				}
				entry["children"] = children
			} else {
				if item.RoutePath == "" || item.PageSource == "" || !strings.HasPrefix(item.RoutePath, "/") {
					return nil, fmt.Errorf("aula: menu %s requires an absolute frontend path and a page source", item.Alias)
				}
				if paths[item.RoutePath] {
					return nil, fmt.Errorf("aula: duplicate frontend path %s", item.RoutePath)
				}
				paths[item.RoutePath] = true
				if !fs.ValidPath(item.PageSource) || item.PageSource == "." {
					return nil, fmt.Errorf("aula: menu %s has an invalid module page source", item.Alias)
				}
				pageKey := "src"
				if item.Kind == menu.ModuleKind {
					pageKey = "module"
				}
				source := "/admin/assets/" + url.PathEscape(item.ModuleName) + "/" + item.PageSource
				routeItem := map[string]any{"name": item.Alias, "path": item.RoutePath, "page": map[string]string{pageKey: source}, "menu": map[string]any{"label": item.Title}}
				if publicRoutes {
					routeItem["public"] = true
				}
				if item.TitleKey != "" {
					routeItem["menu"].(map[string]any)["labelKey"] = item.TitleKey
				}
				if _, ok := routeNames[item.Alias]; ok {
					permission := splitPermission(item.Alias)
					entry["access"], routeItem["access"] = permission, permission
				}
				entry["path"] = item.RoutePath
				routes = append(routes, routeItem)
			}
			if !item.HideMenu {
				navigation = append(navigation, entry)
			}
		}
		return navigation, nil
	}
	navigation, err := build(items)
	if err != nil {
		return nil, err
	}
	if len(routes) > 0 && !paths["/"] {
		routes = append([]map[string]any{{"path": "/", "redirect": routes[0]["path"]}}, routes...)
	}
	app := map[string]any{"id": config.ID, "title": config.Title, "layout": "dual", "tabs": true}
	for key, value := range config.App {
		app[key] = value
	}
	if app["layout"] == "dual" {
		navigation = dualNavigation(navigation)
	}
	if publicRoutes {
		delete(app, "assistant")
	}
	if _, exists := app["locales"]; !exists {
		locales := kit.assets.Locales()
		if len(locales) > 0 {
			choices := make([]map[string]string, 0, len(locales))
			for _, locale := range locales {
				choices = append(choices, map[string]string{"value": locale, "label": localeLabel(locale)})
			}
			app["locales"] = choices
		}
	}
	return map[string]any{"app": app, "routes": routes, "menu": navigation}, nil
}

// dualNavigation maps the menu tree onto Lumi's dual layout. Each top-level
// entry becomes a module in the first column. In the second column, pages
// placed directly in the module form a group named after it, and each
// directory beneath the module forms its own titled group; deeper levels are
// flattened into that group. A top-level page is a module holding just itself.
// Lumi re-sorts the flat list by "order", so each entry's order is set to its
// position in the already-sorted tree; otherwise a page with a low sort value
// would pull its whole group ahead of earlier groups.
func dualNavigation(items []map[string]any) []map[string]any {
	result := make([]map[string]any, 0, len(items))
	for _, item := range items {
		module := navigationMeta(item)
		children, isDirectory := item["children"].([]map[string]any)
		if !isDirectory {
			children = []map[string]any{item}
		}
		for _, child := range children {
			if nested, ok := child["children"].([]map[string]any); ok {
				group := navigationMeta(child)
				for _, page := range navigationPages(nested) {
					page["module"], page["group"] = module, group
					result = append(result, page)
				}
				continue
			}
			child["module"], child["group"] = module, module
			result = append(result, child)
		}
	}
	for index, item := range result {
		item["order"] = index
	}
	return result
}

func navigationMeta(item map[string]any) map[string]any {
	meta := map[string]any{"name": item["name"], "label": item["label"]}
	for _, key := range []string{"labelKey", "icon"} {
		if value, ok := item[key]; ok {
			meta[key] = value
		}
	}
	return meta
}

func navigationPages(items []map[string]any) []map[string]any {
	pages := make([]map[string]any, 0, len(items))
	for _, item := range items {
		if children, ok := item["children"].([]map[string]any); ok {
			pages = append(pages, navigationPages(children)...)
			continue
		}
		pages = append(pages, item)
	}
	return pages
}

func filterModuleMenus(items []*menu.Item, name string) []*menu.Item {
	result := make([]*menu.Item, 0, len(items))
	for _, item := range items {
		if item.ModuleName == name {
			result = append(result, item)
		}
	}
	return result
}

func excludeModuleMenus(items []*menu.Item, name string) []*menu.Item {
	result := make([]*menu.Item, 0, len(items))
	for _, item := range items {
		if item.ModuleName == name {
			continue
		}
		clone := item.Clone()
		clone.ChildItems = excludeModuleMenus(clone.ChildItems, name)
		if clone.Kind != menu.Directory || len(clone.ChildItems) > 0 {
			result = append(result, clone)
		}
	}
	return result
}

func splitPermission(name string) map[string]string {
	index := strings.LastIndex(name, ".")
	if index < 0 {
		return map[string]string{"resource": name, "action": ""}
	}
	return map[string]string{"resource": name[:index], "action": name[index+1:]}
}

func serveAsset(ctx *route.Context, filesystem fs.FS, name string) bool {
	if !fs.ValidPath(name) || name == "." {
		return false
	}
	info, err := fs.Stat(filesystem, name)
	if err != nil || info.IsDir() {
		return false
	}
	http.ServeFileFS(ctx.Response(), ctx.Request(), filesystem, name)
	return true
}

var adminTemplate = template.Must(template.New("admin").Parse(`<!doctype html>
<html lang="en">
<head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>{{.Title}}</title><link rel="stylesheet" href="{{.BaseURL}}/lumi-admin.css"></head>
<body><div id="app"></div><script type="module" src="{{.BaseURL}}/lumi-admin.js" data-config="/admin/config.json"></script></body>
</html>`))
