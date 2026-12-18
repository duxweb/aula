package aula

import (
	"bytes"
	"context"
	"embed"
	"errors"
	"fmt"
	"html/template"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"path"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/duxweb/aula/assets"
	"github.com/duxweb/aula/menu"
	"github.com/duxweb/aula/setup"
	authmiddleware "github.com/duxweb/runa/auth/middleware"
	"github.com/duxweb/runa/route"
)

// MenuTree is handled by the module that stores the navigation, and returns
// the tree administrators manage. Without a handler the navigation is the
// preset menu declared in code.
var MenuTree = RequestOf[struct{}, []*menu.Node]("aula.menu.tree")

// Module lifecycle notifications for whatever stores per-module data, such as
// the navigation. Their payload is the module name.
const (
	// ModuleLoadedEvent follows a plugin's routes, pages and preset menus
	// becoming available at runtime.
	ModuleLoadedEvent = "aula.module.loaded"
	// ModuleUnloadedEvent follows a plugin being stopped; its data is kept.
	ModuleUnloadedEvent = "aula.module.unloaded"
	// ModuleUninstalledEvent follows a plugin being removed for good.
	ModuleUninstalledEvent = "aula.module.uninstalled"
)

// FrontendConfig configures the Lumi admin entry point.
type FrontendConfig struct {
	ID    string
	Title string
	// Home sets the default admin landing page by frontend path (e.g.
	// "/system/files") or registered page route name (e.g. "system.file.list").
	// A saved "site.home" setting overrides this at runtime.
	Home   string
	Public fs.FS

	// Base contains a complete Lumi build, rooted at lumi-admin.js and
	// lumi-admin.css. Nil selects Aula's embedded build. A custom build is
	// served on its own, without falling back to files from the embedded build.
	Base fs.FS

	// BaseURL is the URL prefix for the build. A root-relative path mounts Base
	// there; an absolute HTTP(S) URL loads an externally hosted build instead.
	// It defaults to /admin/lumi and is independent of the /admin page routes.
	BaseURL string

	// Modules lists extra ES module extension URLs (for example "/admin/ext/custom.js"
	// or a CDN URL) appended to /admin/config.json's "modules" list after module
	// extensions and any auto-discovered public/admin/ext/index.js.
	Modules []string

	// Styles lists extra stylesheet URLs (for example "/admin/ext/custom.css")
	// linked into the Admin HTML shell after lumi-admin.css and any auto-discovered
	// public/admin/ext/index.css.
	Styles []string

	Auth  map[string]any
	I18n  map[string]any
	Theme any
	App   map[string]any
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
	app.kit.frontendExtensions.mu.Lock()
	app.kit.frontendExtensions.baseURL = config.BaseURL
	app.kit.frontendExtensions.mu.Unlock()
	app.kit.setFrontendBasePrefix(config.BaseURL)
	group := app.kit.routes.Group("/admin").SkipDoc()
	group.Get("/brand/{file}", func(ctx *route.Context) error {
		if serveAsset(ctx, adminBrand, "assets/brand/"+ctx.Param[string]("file")) {
			return nil
		}
		return ctx.Error(http.StatusNotFound, "Brand asset not found")
	}).SkipAuth().SkipPermission()
	group.Get("/config.json", func(ctx *route.Context) error {
		ctx.Response().Header().Set("Cache-Control", "no-store")
		ctx.Response().Header().Set("Vary", "Authorization, Cookie, Accept-Language")
		return ctx.JSON(app.frontendConfig(ctx.Context(), ctx.Request().Header.Get("Accept-Language")))
	})
	group.Get("/manifest.json", func(ctx *route.Context) error {
		ctx.Response().Header().Set("Cache-Control", "no-store")
		ctx.Response().Header().Set("Vary", "Authorization, Cookie")
		nodes, err := Request(ctx.Context(), app.kit, MenuTree, struct{}{})
		if err != nil && !errors.Is(err, ErrNoHandler) {
			return err
		}
		info := AuthInfo(ctx)
		branding := app.branding(ctx.Context())
		document, err := app.kit.manifestContext(ctx.Context(), config, nodes, func(permission string) bool {
			return app.kit.auth.Checker().Check(ctx, info, permission) == nil
		}, branding["site.home"], config.Home)
		if err != nil {
			return err
		}
		if appConfig, ok := document["app"].(map[string]any); ok && app.kit.ready() {
			// A module that fails to answer leaves the admin working without its options.
			if err := app.kit.appConfig(ctx.Context(), appConfig, info); err != nil {
				app.kit.Logger().Warn("app options skipped", "error", err)
			}
		}
		if appConfig, ok := document["app"].(map[string]any); ok {
			login := app.loginBrand(branding)
			if title, _ := login["title"].(string); title != "" {
				appConfig["title"] = title
			}
			if logo, _ := login["logo"].(string); logo != "" {
				appConfig["logo"] = logo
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
		if !app.kit.assets.LocaleEnabled(locale) {
			return ctx.Error(http.StatusNotFound, "Locale not found")
		}
		body, tag, err := app.kit.assets.LocaleDocument(locale)
		if err != nil {
			return ctx.Error(http.StatusNotFound, "Locale not found")
		}
		header := ctx.Response().Header()
		header.Set("Cache-Control", "no-cache")
		header.Set("ETag", tag)
		if matchesETag(ctx.Request().Header.Get("If-None-Match"), tag) {
			return ctx.SendStatus(http.StatusNotModified)
		}
		return ctx.SendStream(body, "application/json; charset=utf-8")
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
		var peek [512]byte
		n, err := io.ReadFull(reader, peek[:])
		if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
			return err
		}
		contentType := http.DetectContentType(peek[:n])
		inline := contentType == "image/png" || contentType == "image/jpeg" || contentType == "image/gif" || contentType == "image/webp"
		if !inline {
			contentType = "application/octet-stream"
			ctx.Response().Header().Set("Content-Disposition", "attachment")
		}
		ctx.Response().Header().Set("Content-Type", contentType)
		ctx.Response().Header().Set("X-Content-Type-Options", "nosniff")
		ctx.Response().Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		if seeker, ok := reader.(io.ReadSeeker); ok {
			if _, seekErr := seeker.Seek(0, io.SeekStart); seekErr == nil {
				http.ServeContent(ctx.Response(), ctx.Request(), path.Base(name), time.Time{}, seeker)
				return nil
			}
		}
		ctx.Response().WriteHeader(http.StatusOK)
		_, err = io.Copy(ctx.Response(), io.MultiReader(bytes.NewReader(peek[:n]), reader))
		return err
	}).SkipDoc().SkipAuth().SkipPermission()
	group.Get("/assets/{module}/{file...}", func(ctx *route.Context) error {
		module, name := ctx.Param[string]("module"), ctx.Param[string]("file")
		if !fs.ValidPath(module) || strings.Contains(module, "/") || !fs.ValidPath(name) || name == "." {
			return ctx.Error(http.StatusNotFound, "Asset not found")
		}
		transform := app.kit.pageTransform(module, name)
		publicPath := "admin/assets/" + module + "/" + name
		if config.Public != nil && transform == nil && serveAsset(ctx, config.Public, publicPath) {
			return nil
		}
		var data []byte
		if config.Public != nil && transform != nil {
			if override, err := fs.ReadFile(config.Public, publicPath); err == nil {
				data = override
			}
		}
		if data == nil {
			file, err := app.kit.assets.Open(module, name)
			if err != nil {
				return ctx.Error(http.StatusNotFound, "Asset not found")
			}
			defer file.Close()
			info, err := file.Stat()
			if err != nil || info.IsDir() {
				return ctx.Error(http.StatusNotFound, "Asset not found")
			}
			if seeker, ok := file.(io.ReadSeeker); ok && transform == nil {
				http.ServeContent(ctx.Response(), ctx.Request(), path.Base(name), time.Time{}, seeker)
				return nil
			}
			data, err = io.ReadAll(file)
			if err != nil {
				return err
			}
		}
		if transform != nil {
			info := AuthInfo(ctx)
			var err error
			data, err = transform(ctx.Context(), data, func(permission string) bool {
				return app.kit.auth.Checker().Check(ctx, info, permission) == nil
			})
			if err != nil {
				return err
			}
			// Assembled per reader, so never reused for another one.
			ctx.Response().Header().Set("Cache-Control", "no-store")
			ctx.Response().Header().Set("Vary", "Authorization, Cookie")
		}
		http.ServeContent(ctx.Response(), ctx.Request(), path.Base(name), time.Time{}, bytes.NewReader(data))
		return nil
	}).Use(func(next route.Handler) route.Handler {
		optional := authmiddleware.Optional()(func(*route.Context) error { return nil })
		return func(ctx *route.Context) error {
			// Assets are public; try optional auth only when registered and fall back to anonymous on stale/invalid tokens.
			if app.kit.auth.Of("default") != nil {
				if err := optional(ctx); err != nil {
					SetAuthInfo(ctx, nil)
				}
			}
			return next(ctx)
		}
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
		return app.kit.renderLumiShell(ctx.Response(), config.Title, "/admin/config.json", app.frontendStyles())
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
		// One live stream per tab carries every realtime message; see realtime.go.
		"data":    map[string]any{"url": "/api/admin", "live": "/realtime"},
		"auth":    authConfig,
		"access":  map[string]string{"separator": "."},
		"panels":  map[string]any{"manifest": "/admin/manifest.json", "manifestAuth": "protected"},
		"modules": app.frontendModules(),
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
		saved := app.branding(ctx)
		panel := document["panels"].(map[string]any)
		login := app.loginConfig(saved)
		login["locales"] = app.kit.frontendLocales(config.App)
		panel["login"] = login
		id, _ := config.App["id"].(string)
		if id == "" {
			id = config.ID
		}
		panel["shellStorageKey"] = "lumi:" + id + ":shell"
		if brand := app.themeBrand(saved); brand != "" {
			panel["brand"] = brand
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

//go:embed assets/brand/logo-icon.svg assets/brand/login-arch.webp assets/brand/profile-light.webp assets/brand/profile-dark.webp
var adminBrand embed.FS

// matchesETag reports whether an If-None-Match header names the tag. The
// comparison is weak, as the header allows for a GET.
func matchesETag(header, tag string) bool {
	for _, candidate := range strings.Split(header, ",") {
		candidate = strings.TrimPrefix(strings.TrimSpace(candidate), "W/")
		if candidate == "*" || candidate == tag {
			return true
		}
	}
	return false
}

// LocaleLabel names a locale for its readers: the name the host set for it,
// or the language's own name for itself. The language switcher, the language
// list and localized form fields all show this one name.
func (kit *Kit) LocaleLabel(locale string) string {
	if name := kit.assets.LocaleName(locale); name != "" {
		return name
	}
	return NativeLocaleName(locale)
}

// NativeLocaleName is a language's name in that language, which its readers
// recognize whatever the interface language is. An unknown locale is its code.
func NativeLocaleName(locale string) string {
	if name, ok := nativeLocaleNames[locale]; ok {
		return name
	}
	return locale
}

var nativeLocaleNames = map[string]string{
	"en-US": "English", "en-GB": "English (UK)", "zh-CN": "简体中文", "zh-TW": "繁體中文", "zh-Hant": "繁體中文", "zh-HK": "繁體中文（香港）",
	"ja-JP": "日本語", "ko-KR": "한국어", "fr-FR": "Français", "de-DE": "Deutsch", "es-ES": "Español", "pt-BR": "Português (Brasil)",
	"pt-PT": "Português", "it-IT": "Italiano", "ru-RU": "Русский", "ar-SA": "العربية", "vi-VN": "Tiếng Việt", "th-TH": "ไทย",
	"id-ID": "Bahasa Indonesia", "tr-TR": "Türkçe", "nl-NL": "Nederlands", "pl-PL": "Polski",
}

// Manifest builds the Lumi routes and navigation a caller may use.
//
// Routes come from the registered page routes alone, so adding, moving or
// deleting a menu never changes which pages exist. Navigation comes from
// nodes, the stored menu tree; nil selects the preset menu declared in code.
// A route node is shown when its page is registered and permitted, a hidden
// node never, and a group only while something inside it is shown.
func (kit *Kit) Manifest(config FrontendConfig, nodes []*menu.Node, can func(string) bool) (map[string]any, error) {
	return kit.ManifestContext(context.Background(), config, nodes, can)
}

// ManifestContext builds the manifest for the authenticated context, including published reports.
func (kit *Kit) ManifestContext(ctx context.Context, config FrontendConfig, nodes []*menu.Node, can func(string) bool) (map[string]any, error) {
	return kit.manifestContext(ctx, config, nodes, can, config.Home)
}

func (kit *Kit) manifestContext(ctx context.Context, config FrontendConfig, nodes []*menu.Node, can func(string) bool, homeCandidates ...string) (map[string]any, error) {
	permissioned := kit.capabilityIndex().permissioned
	installing := false
	if kit.setup != nil {
		state, err := kit.setup.State()
		if err != nil {
			return nil, err
		}
		installing = state != setup.Ready
	}
	pages := map[string]menu.PageRoute{}
	routes := make([]map[string]any, 0)
	pageList := kit.pages.List()
	for _, page := range pageList {
		// The installer is the whole admin until installation completes, and
		// is absent afterwards.
		permName := strings.TrimSpace(page.Permission)
		explicitPerm := permName != ""
		if !explicitPerm {
			permName = page.Name
		}
		requiresPerm := explicitPerm || permissioned[permName]
		if (page.Owner == "install") != installing || (requiresPerm && can != nil && !can(permName)) {
			continue
		}
		page.Path = page.FrontendPath()
		pages[page.Name] = page
		source := map[string]string{"src": "/admin/assets/" + url.PathEscape(page.Owner) + "/" + page.Page}
		if page.Module != "" {
			source = map[string]string{"module": "/admin/assets/" + url.PathEscape(page.Owner) + "/" + page.Module}
		}
		label := map[string]any{"label": page.Title}
		if page.TitleKey != "" {
			label["labelKey"] = page.TitleKey
		}
		item := map[string]any{"name": page.Name, "path": page.Path, "page": source, "menu": label}
		if installing {
			item["public"] = true
		}
		if requiresPerm {
			item["access"] = splitPermission(permName)
		}
		routes = append(routes, item)
	}
	if installing {
		// Nothing is stored yet: the installer's pages are the navigation.
		nodes = nil
		for _, page := range pageList {
			if page.Owner == "install" {
				nodes = append(nodes, &menu.Node{Kind: menu.Route, Route: page.Name, Source: page.Owner})
			}
		}
	} else if nodes == nil {
		nodes = menu.FromItems(kit.menus.Items())
	}
	publishedPermissions := map[string]string{}
	if !installing && kit.ReportAllowed(ctx, "") {
		nodes, routes = kit.manifestPublished(ctx, nodes, routes, pages, publishedPermissions, can)
	}
	home := ""
	iframeSeq := 0
	framePaths := map[string]bool{}
	for _, page := range pages {
		framePaths[strings.ToLower(strings.TrimRight(page.Path, "/"))] = true
	}
	usedNames := map[string]bool{}
	var unnamed []map[string]any
	var conflict error
	var build func([]*menu.Node) []map[string]any
	build = func(nodes []*menu.Node) []map[string]any {
		nodes = slices.DeleteFunc(slices.Clone(nodes), func(n *menu.Node) bool { return n == nil || n.Hidden })
		sort.SliceStable(nodes, func(i, j int) bool { return nodes[i].Sort < nodes[j].Sort })
		navigation := make([]map[string]any, 0, len(nodes))
		for _, node := range nodes {
			name := node.NameOr("")
			entry := map[string]any{"name": name, "type": "page", "order": node.Sort}
			label, labelKey, icon := "", "", node.Icon
			switch node.Kind {
			case menu.Group:
				children := build(node.Children)
				if len(children) == 0 {
					continue
				}
				entry["type"], entry["children"] = "directory", children
				if preset, ok := kit.menus.Lookup(node.PresetKey); ok {
					label, labelKey = preset.Title, preset.TitleKey
					if icon == "" {
						icon = preset.IconName
					}
				}
			case menu.Route:
				page, ok := pages[node.Route]
				if !ok {
					continue
				}
				label, labelKey = page.Title, page.TitleKey
				if icon == "" {
					icon = page.Icon
				}
				if icon == "" {
					preset, _ := kit.menus.Lookup(node.Route)
					icon = preset.IconName
				}
				entry["path"] = page.Path
				if permission := publishedPermissions[page.Name]; permission != "" {
					entry["access"] = splitPermission(permission)
				} else {
					permName := strings.TrimSpace(page.Permission)
					explicitPerm := permName != ""
					if !explicitPerm {
						permName = page.Name
					}
					if explicitPerm || permissioned[permName] {
						entry["access"] = splitPermission(permName)
					}
				}
				if home == "" && !page.HasParams() {
					home = page.Path
				}
			case menu.Link:
				if node.URL == "" {
					continue
				}
				entry["type"], entry["href"], entry["target"] = "link", node.URL, "_blank"
			case menu.Iframe:
				if node.URL == "" {
					continue
				}
				embedPath := "/embed/" + strconv.FormatUint(node.ID, 10)
				if node.ID == 0 {
					for {
						iframeSeq++
						embedPath = "/embed/item-" + strconv.Itoa(iframeSeq)
						if !framePaths[embedPath] {
							break
						}
					}
				} else if framePaths[embedPath] {
					conflict = fmt.Errorf("menu: duplicate iframe path %s", embedPath)
				}
				framePaths[embedPath] = true
				entry["type"], entry["path"], entry["iframe"] = "iframe", embedPath, node.URL
			default:
				continue
			}
			// The browser shows the title entered for its language, then the
			// translated key, then a title entered for another language.
			if titles := enteredTitles(node); len(titles) > 0 {
				entry["labels"] = titles
				if label == "" {
					label = node.AnyTitle()
				}
			}
			if name == "" {
				unnamed = append(unnamed, entry)
			} else if usedNames[name] {
				conflict = fmt.Errorf("menu: duplicate navigation name %s", name)
			} else {
				usedNames[name] = true
			}
			if label == "" {
				label = name
			}
			entry["label"] = label
			if labelKey != "" {
				entry["labelKey"] = labelKey
			}
			if icon != "" {
				entry["icon"] = icon
			}
			navigation = append(navigation, entry)
		}
		return navigation
	}
	navigation := build(nodes)
	if conflict != nil {
		return nil, conflict
	}
	// Reserve every emitted stable name first, including later route and preset
	// names that happen to use the generated naming convention.
	seq := 0
	for _, entry := range unnamed {
		for {
			seq++
			name := "menu.item-" + strconv.Itoa(seq)
			if !usedNames[name] {
				entry["name"] = name
				if entry["label"] == "" {
					entry["label"] = name
				}
				break
			}
		}
	}
	// The home page leads the routes, wherever its module registered it.
	targetHome := ""
	if !installing {
		targetHome = resolveManifestHome(homeCandidates, pages, routes)
	}
	if targetHome != "" && targetHome != "/" {
		relocateRootRoute(routes, navigation)
		routes = append([]map[string]any{{"path": "/", "redirect": targetHome}}, routes...)
	} else {
		hasHome := false
		for index, item := range routes {
			if item["path"] == "/" {
				hasHome = true
				routes = append([]map[string]any{item}, append(routes[:index:index], routes[index+1:]...)...)
				break
			}
		}
		if len(routes) > 0 && !hasHome {
			if home == "" {
				for _, item := range routes {
					pathValue, _ := item["path"].(string)
					name, _ := item["name"].(string)
					if pathValue != "" && !pages[name].HasParams() {
						home = pathValue
						break
					}
				}
			}
			if home != "" {
				routes = append([]map[string]any{{"path": "/", "redirect": home}}, routes...)
			}
		}
	}
	app := map[string]any{"id": config.ID, "title": config.Title, "layout": "dual", "tabs": true}
	for key, value := range config.App {
		app[key] = value
	}
	if targetHome != "" && targetHome != "/" {
		app["home"] = targetHome
	}
	if app["layout"] == "dual" {
		navigation = kit.dualNavigation(navigation)
	}
	if installing {
		delete(app, "assistant")
	}
	if locales := kit.frontendLocales(app); locales != nil {
		app["locales"] = locales
	}
	return map[string]any{"app": app, "routes": routes, "menu": navigation}, nil
}

func (kit *Kit) frontendLocales(app map[string]any) any {
	if choices, ok := app["locales"]; ok {
		return choices
	}
	locales := kit.assets.Locales()
	choices := make([]map[string]string, 0, len(locales))
	for _, locale := range locales {
		choices = append(choices, map[string]string{"value": locale, "label": kit.LocaleLabel(locale)})
	}
	return choices
}

func enteredTitles(node *menu.Node) map[string]string {
	titles := map[string]string{}
	for locale, title := range node.Titles {
		if title = strings.TrimSpace(title); title != "" {
			titles[locale] = title
		}
	}
	return titles
}

// resolveManifestHome picks the first configured home candidate that matches a
// non-parameterized, permitted page route by route name or frontend path.
func resolveManifestHome(candidates []string, pages map[string]menu.PageRoute, routes []map[string]any) string {
	for _, raw := range candidates {
		candidate := strings.TrimSpace(raw)
		if candidate == "" {
			continue
		}
		if page, ok := pages[candidate]; ok && !page.HasParams() {
			return page.Path
		}
		if !strings.HasPrefix(candidate, "/") {
			continue
		}
		cleaned := path.Clean(candidate)
		if strings.ContainsAny(cleaned, ":*{}") {
			continue
		}
		for _, item := range routes {
			routePath, _ := item["path"].(string)
			if routePath != cleaned || item["page"] == nil {
				continue
			}
			if name, _ := item["name"].(string); name != "" && pages[name].HasParams() {
				continue
			}
			return cleaned
		}
	}
	return ""
}

// relocateRootRoute moves an existing "/" page route (and any matching menu
// entries) to a non-colliding fallback path so "/" can redirect to custom home.
func relocateRootRoute(routes []map[string]any, navigation []map[string]any) {
	rootIndex := -1
	usedPaths := make(map[string]bool, len(routes))
	for index, item := range routes {
		routePath, _ := item["path"].(string)
		if routePath == "/" && rootIndex == -1 {
			rootIndex = index
		}
		if routePath != "" {
			usedPaths[strings.ToLower(strings.TrimRight(routePath, "/"))] = true
		}
	}
	if rootIndex == -1 {
		return
	}
	name, _ := routes[rootIndex]["name"].(string)
	base := "/home"
	if name != "" {
		candidate := "/" + strings.TrimLeft(strings.ReplaceAll(name, ".", "/"), "/")
		if cleaned := path.Clean(candidate); cleaned != "/" && cleaned != "." {
			base = cleaned
		}
	}
	fallback := base
	for suffix := 2; usedPaths[strings.ToLower(strings.TrimRight(fallback, "/"))]; suffix++ {
		fallback = fmt.Sprintf("%s-%d", base, suffix)
	}
	routes[rootIndex]["path"] = fallback
	rewriteNavigationPath(navigation, "/", fallback)
}

func rewriteNavigationPath(items []map[string]any, from, to string) {
	for _, item := range items {
		if routePath, _ := item["path"].(string); routePath == from {
			item["path"] = to
		}
		if children, ok := item["children"].([]map[string]any); ok {
			rewriteNavigationPath(children, from, to)
		}
	}
}

// dualNavigation maps the menu tree onto Lumi's dual layout. Each top-level
// entry becomes a module in the first column. In the second column, pages
// placed directly in the module form a group named after it, and each
// directory beneath the module forms its own titled group; deeper levels are
// flattened into that group. A top-level page is a module holding just itself.
// Lumi re-sorts the flat list by "order", so each entry's order is set to its
// position in the already-sorted tree; otherwise a page with a low sort value
// would pull its whole group ahead of earlier groups.
func (kit *Kit) dualNavigation(items []map[string]any) []map[string]any {
	result := make([]map[string]any, 0, len(items))
	for _, item := range items {
		// A short rail label is independent of the group and page titles.
		// The stable name survives even when a stored group outlives its preset.
		group := navigationMeta(item)
		module := group
		name, _ := item["name"].(string)
		key := name + ".rail"
		if label, ok := kit.assets.ModuleText(assets.FallbackLocale, key); ok {
			module = navigationMeta(item)
			module["label"], module["labelKey"] = label, key
		}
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
			child["module"], child["group"] = module, group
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
	for _, key := range []string{"labelKey", "labels", "icon"} {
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

func fsHasFile(filesystem fs.FS, name string) bool {
	if filesystem == nil || !fs.ValidPath(name) || name == "." {
		return false
	}
	info, err := fs.Stat(filesystem, name)
	return err == nil && !info.IsDir()
}

func appendUniqueTrimmed(base []string, extra ...string) []string {
	result := make([]string, 0, len(base)+len(extra))
	seen := make(map[string]struct{}, len(base)+len(extra))
	for _, raw := range base {
		item := strings.TrimSpace(raw)
		if item == "" {
			continue
		}
		if _, ok := seen[item]; ok {
			continue
		}
		seen[item] = struct{}{}
		result = append(result, item)
	}
	for _, raw := range extra {
		item := strings.TrimSpace(raw)
		if item == "" {
			continue
		}
		if _, ok := seen[item]; ok {
			continue
		}
		seen[item] = struct{}{}
		result = append(result, item)
	}
	return result
}

func (app *App) frontendModules() []string {
	modules := app.kit.assets.ExtensionURLs("/admin/assets")
	if app.frontend == nil {
		return modules
	}
	if fsHasFile(app.frontend.Public, "admin/ext/index.js") {
		modules = appendUniqueTrimmed(modules, "/admin/ext/index.js")
	}
	return appendUniqueTrimmed(modules, app.frontend.Modules...)
}

func (app *App) frontendStyles() []string {
	if app.frontend == nil {
		return nil
	}
	var styles []string
	if fsHasFile(app.frontend.Public, "admin/ext/index.css") {
		styles = appendUniqueTrimmed(styles, "/admin/ext/index.css")
	}
	return appendUniqueTrimmed(styles, app.frontend.Styles...)
}

var adminTemplate = template.Must(template.New("admin").Parse(`<!doctype html>
<html lang="en">
<head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>{{.Title}}</title><link rel="stylesheet" href="{{.BaseURL}}/lumi-admin.css">{{range .Styles}}<link rel="stylesheet" href="{{.}}">{{end}}</head>
<body><div id="app"></div><script type="module" src="{{.BaseURL}}/lumi-admin.js" data-config="{{.ConfigURL}}"></script></body>
</html>`))

// RenderLumiShell serves a Lumi application using the configured asset build and a module's configuration.
func (kit *Kit) RenderLumiShell(w io.Writer, title, configURL string) error {
	return kit.renderLumiShell(w, title, configURL, nil)
}

func (kit *Kit) renderLumiShell(w io.Writer, title, configURL string, styles []string) error {
	kit.frontendExtensions.mu.RLock()
	base := kit.frontendExtensions.baseURL
	kit.frontendExtensions.mu.RUnlock()
	if base == "" {
		base = "/admin/lumi"
	}
	return adminTemplate.Execute(w, struct {
		Title     string
		BaseURL   string
		ConfigURL string
		Styles    []string
	}{
		Title:     title,
		BaseURL:   base,
		ConfigURL: configURL,
		Styles:    styles,
	})
}
