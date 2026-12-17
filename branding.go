package aula

import (
	"context"
	"io/fs"
	"maps"
	"path"
	"regexp"
	"strings"
	"sync"
	"time"
)

type brandingCache struct {
	mu      sync.Mutex
	values  map[string]string
	expires time.Time
}

// InvalidateBranding refreshes configuration and manifest branding after a
// settings transaction commits. Module Kits share the same cache.
func (kit *Kit) InvalidateBranding() {
	kit.branding.mu.Lock()
	defer kit.branding.mu.Unlock()
	kit.branding.values = nil
	kit.branding.expires = time.Time{}
}

func (app *App) branding(ctx context.Context) map[string]string {
	cache := app.kit.branding
	// Serializing a miss also prevents an in-flight old load from surviving an
	// invalidation. The returned map is private to the caller.
	cache.mu.Lock()
	defer cache.mu.Unlock()
	if cache.values != nil && time.Now().Before(cache.expires) {
		return maps.Clone(cache.values)
	}
	values, err := app.kit.Settings().Get(ctx, brandingSettings...)
	if err != nil {
		app.kit.Logger().ErrorContext(ctx, "Could not load admin branding", "error", err)
		return nil
	}
	cache.values = maps.Clone(values)
	cache.expires = time.Now().Add(time.Minute)
	return values
}

// Only these fields can cross the public sign-in boundary. Page modules
// belong to the deployed application and cannot be selected by a setting.
var loginFields = map[string]string{
	"site.title": "title", "site.logo": "logo", "site.copyright": "copyright",
	"login.badge": "badge", "login.hero_image": "heroImage", "login.hero_image_dark": "heroImageDark",
	"login.form_title": "formTitle", "login.subtitle": "subtitle",
}
var brandingSettings = func() []string {
	keys := []string{"site.home", "site.brand"}
	for key := range loginFields {
		keys = append(keys, key)
	}
	return keys
}()

type loginFeature struct {
	Icon        string `json:"icon,omitempty" toml:"icon"`
	Title       string `json:"title" toml:"title"`
	Description string `json:"description,omitempty" toml:"description"`
}

func (app *App) loginBrand(saved map[string]string) map[string]any {
	title := app.frontend.Title
	if t, _ := app.frontend.App["title"].(string); t != "" {
		title = t
	}
	logo, _ := app.frontend.App["logo"].(string)
	if logo == "" {
		logo = "/admin/brand/logo-icon.svg"
	}
	login := map[string]any{"title": title, "logo": logo, "variant": "signal"}
	cfg := app.kit.Config()
	for key, field := range loginFields {
		value := strings.TrimSpace(saved[key])
		if value == "" && cfg != nil {
			_, name := SettingGroup(key)
			value = strings.TrimSpace(cfg.GetString("app.admin.login."+name, ""))
		}
		if value != "" {
			login[field] = value
		}
	}
	if login["badge"] == nil {
		login["badge"] = strings.ToUpper(login["title"].(string)) + " / WORKSPACE"
	}
	return login
}

var brandHex = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

// themeBrand returns only a validated, public color. A blank setting restores the host value.
func (app *App) themeBrand(saved map[string]string) string {
	if color := strings.TrimSpace(saved["site.brand"]); brandHex.MatchString(color) {
		return color
	}
	if cfg := app.kit.Config(); cfg != nil {
		if color := strings.TrimSpace(cfg.GetString("app.admin.theme.brand", "")); brandHex.MatchString(color) {
			return color
		}
	}
	return ""
}

func (app *App) loginConfig(saved map[string]string) map[string]any {
	login := app.loginBrand(saved)
	cfg := app.kit.Config()
	if cfg != nil {
		// Optional illustration copy is deployment-only. Ignore retired database overrides.
		for key, field := range map[string]string{"hero_title": "heroTitle", "hero_description": "heroDescription", "hero_highlight": "heroHighlight"} {
			if value := strings.TrimSpace(cfg.GetString("app.admin.login."+key, "")); value != "" {
				login[field] = value
			}
		}
		var features []loginFeature
		if err := cfg.Bind("app.admin.login.features", &features); err == nil && features != nil {
			login["features"] = features
		}
		for key, field := range map[string]string{"login": "page", "register": "registerPage"} {
			file := strings.TrimSpace(cfg.GetString("app.admin."+key+".page", ""))
			if !strings.HasPrefix(file, "/admin/") || !fs.ValidPath(strings.TrimPrefix(file, "/")) || strings.ContainsAny(file, "\\?#%") {
				continue
			}
			switch path.Ext(file) {
			case ".json":
				login[field] = map[string]string{"src": file}
			case ".js", ".mjs":
				login[field] = map[string]string{"module": file}
			}
		}
	}
	return login
}
