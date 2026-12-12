package aula

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/duxweb/aula/assets"
	"github.com/duxweb/runa/core"
	"github.com/duxweb/runa/route"
)

type localeContextKey struct{}

type i18nConfig struct {
	mu            sync.Mutex
	defaultLocale atomic.Pointer[string]
	extraSources  atomic.Pointer[[]route.LangSource]
	loaders       []func(context.Context) error
	configured    bool
}

func newI18nConfig() *i18nConfig {
	cfg := &i18nConfig{}
	def := assets.FallbackLocale
	cfg.defaultLocale.Store(&def)
	return cfg
}

// WithLocale stores the negotiated request locale on ctx so service-layer code can inspect it.
func WithLocale(ctx context.Context, locale string) context.Context {
	locale = strings.TrimSpace(locale)
	if ctx == nil || locale == "" {
		return ctx
	}
	return context.WithValue(ctx, localeContextKey{}, locale)
}

// LocaleFromContext returns the negotiated request locale stored by Aula's route i18n middleware.
func LocaleFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	if v, ok := ctx.Value(localeContextKey{}).(string); ok {
		return v
	}
	return ""
}

// DefaultLocale returns the host's default locale (defaults to "en-US").
func (kit *Kit) DefaultLocale() string {
	if kit == nil || kit.i18n == nil {
		return assets.FallbackLocale
	}
	if p := kit.i18n.defaultLocale.Load(); p != nil && *p != "" {
		return *p
	}
	return assets.FallbackLocale
}

// SetDefaultLocale overrides the fallback locale used when a request carries no
// matching language preference (defaults to "en-US"). Safe to call during Register/Boot.
func (kit *Kit) SetDefaultLocale(locale string) {
	if kit == nil || kit.i18n == nil {
		return
	}
	locale = strings.ReplaceAll(strings.TrimSpace(locale), "_", "-")
	if !assets.ValidLocale(locale) {
		return
	}
	kit.i18n.defaultLocale.Store(&locale)
}

// AddLangSource appends custom request language resolvers (for example, reading a
// logged-in user's saved locale or tenant default). Custom sources run after explicit
// `?lang=` query and `X-Lang` header overrides, and before `lang` cookie and `Accept-Language`.
func (kit *Kit) AddLangSource(sources ...route.LangSource) {
	if kit == nil || kit.i18n == nil {
		return
	}
	kit.i18n.mu.Lock()
	defer kit.i18n.mu.Unlock()
	var current []route.LangSource
	if p := kit.i18n.extraSources.Load(); p != nil {
		current = *p
	}
	next := make([]route.LangSource, len(current), len(current)+len(sources))
	copy(next, current)
	for _, src := range sources {
		if src != nil {
			next = append(next, src)
		}
	}
	kit.i18n.extraSources.Store(&next)
}

// OnLoadLanguages registers a host or module callback that loads runtime language
// definitions and translation overrides into AssetRegistry (for example, from a database).
func (kit *Kit) OnLoadLanguages(loader func(context.Context) error) {
	if kit == nil || kit.i18n == nil || loader == nil {
		return
	}
	kit.i18n.mu.Lock()
	kit.i18n.loaders = append(kit.i18n.loaders, loader)
	kit.i18n.mu.Unlock()
}

// LoadLanguages runs all registered language loaders. It reports whether at least
// one loader was registered and ran without error.
func (kit *Kit) LoadLanguages(ctx context.Context) (bool, error) {
	if kit == nil || kit.i18n == nil {
		return false, nil
	}
	kit.i18n.mu.Lock()
	loaders := append([]func(context.Context) error(nil), kit.i18n.loaders...)
	kit.i18n.mu.Unlock()
	if len(loaders) == 0 {
		return false, nil
	}
	for _, loader := range loaders {
		if err := loader(ctx); err != nil {
			return false, err
		}
	}
	return true, nil
}

func (kit *Kit) matchStrict(raw string) string {
	if kit == nil || kit.assets == nil {
		return ""
	}
	if matched, ok := kit.assets.MatchLocaleStrict(raw); ok {
		return matched
	}
	return ""
}

// configureRouteI18n bridges Aula's module locale catalog into Runa's route engine so
// ctx.Lang(), ctx.T(key, params), ctx.Error(status, key, params), and LocaleFromContext(ctx.Context())
// automatically negotiate and translate messages per request. Idempotent.
func (kit *Kit) configureRouteI18n(routes *route.Registry) {
	if kit == nil || routes == nil {
		return
	}
	if kit.i18n != nil {
		kit.i18n.mu.Lock()
		if kit.i18n.configured {
			kit.i18n.mu.Unlock()
			return
		}
		kit.i18n.configured = true
		kit.i18n.mu.Unlock()
	}

	routes.Lang(route.Lang{
		Default: assets.FallbackLocale,
		Sources: []route.LangSource{
			// 1. Explicit per-request query override: ?lang=zh-CN
			route.LangSourceFunc(func(r *http.Request) string {
				if r == nil || r.URL == nil || r.URL.RawQuery == "" || !strings.Contains(r.URL.RawQuery, "lang=") {
					return ""
				}
				return kit.matchStrict(r.URL.Query().Get("lang"))
			}),
			// 2. Explicit API / mobile header override: X-Lang: zh-CN
			route.LangSourceFunc(func(r *http.Request) string {
				if r == nil {
					return ""
				}
				if vals := r.Header["X-Lang"]; len(vals) > 0 && vals[0] != "" {
					return kit.matchStrict(vals[0])
				}
				return ""
			}),
			// 3. Host / module custom sources (e.g. authenticated user profile preference)
			route.LangSourceFunc(func(r *http.Request) string {
				if r == nil || kit.i18n == nil {
					return ""
				}
				p := kit.i18n.extraSources.Load()
				if p == nil || len(*p) == 0 {
					return ""
				}
				for _, src := range *p {
					if raw := strings.TrimSpace(src.Resolve(r)); raw != "" {
						if matched := kit.matchStrict(raw); matched != "" {
							return matched
						}
					}
				}
				return ""
			}),
			// 4. Browser cookie: lang=zh-CN (skip cookie parsing unless "lang=" is present)
			route.LangSourceFunc(func(r *http.Request) string {
				if r == nil {
					return ""
				}
				if vals := r.Header["Cookie"]; len(vals) == 0 || !strings.Contains(vals[0], "lang=") {
					return ""
				}
				if cookie, err := r.Cookie("lang"); err == nil {
					return kit.matchStrict(cookie.Value)
				}
				return ""
			}),
			// 5. Standard browser/client Accept-Language header
			route.LangSourceFunc(func(r *http.Request) string {
				if r == nil {
					return ""
				}
				if vals := r.Header["Accept-Language"]; len(vals) > 0 && vals[0] != "" {
					return kit.matchStrict(vals[0])
				}
				return ""
			}),
			// 6. Dynamic host default locale (honors kit.SetDefaultLocale called during Register/Boot)
			route.LangSourceFunc(func(*http.Request) string {
				return kit.DefaultLocale()
			}),
		},
	})

	routes.Translator(route.TranslatorFunc(func(_ *route.Context, currentLang, message string, params core.Map) string {
		return kit.Translate(currentLang, message, params)
	}))

	routes.Use(func(next route.Handler) route.Handler {
		return func(ctx *route.Context) error {
			if !kit.shouldSkipAccessLog(ctx) {
				if loc := ctx.Lang(); loc != "" {
					ctx.SetContext(WithLocale(ctx.Context(), loc))
				}
			}
			return next(ctx)
		}
	})
}

func (kit *Kit) lookupText(locale, key string) (string, bool) {
	if kit == nil || kit.assets == nil || key == "" {
		return "", false
	}
	if locale != "" {
		if text, ok := kit.assets.Translate(locale, key); ok {
			return text, true
		}
	}
	def := kit.DefaultLocale()
	if def != "" && def != locale {
		if text, ok := kit.assets.Translate(def, key); ok {
			return text, true
		}
	}
	if assets.FallbackLocale != locale && assets.FallbackLocale != def {
		if text, ok := kit.assets.Translate(assets.FallbackLocale, key); ok {
			return text, true
		}
	}
	return "", false
}

func formatMessage(text string, params core.Map) string {
	if text == "" || len(params) == 0 || strings.IndexByte(text, '{') < 0 {
		return text
	}
	if len(params) == 1 {
		for k, v := range params {
			return strings.ReplaceAll(text, "{"+k+"}", fmt.Sprint(v))
		}
	}
	pairs := make([]string, 0, len(params)*2)
	for k, v := range params {
		pairs = append(pairs, "{"+k+"}", fmt.Sprint(v))
	}
	return strings.NewReplacer(pairs...).Replace(text)
}

// Translate resolves key in locale (falling back to DefaultLocale, then en-US, then key)
// and formats optional `{param}` placeholders.
func (kit *Kit) Translate(locale, key string, params ...core.Map) string {
	if key == "" {
		return ""
	}
	loc := strings.TrimSpace(locale)
	if loc == "" {
		loc = kit.DefaultLocale()
	} else {
		loc = kit.Locale(loc)
	}
	text := key
	if translated, ok := kit.lookupText(loc, key); ok {
		text = translated
	}
	if len(params) > 0 && len(params[0]) > 0 {
		return formatMessage(text, params[0])
	}
	return text
}

// T translates key using the negotiated request locale stored on ctx (or DefaultLocale
// for background jobs/schedules) and formats optional `{param}` placeholders.
func (kit *Kit) T(ctx context.Context, key string, params ...core.Map) string {
	return kit.Translate(LocaleFromContext(ctx), key, params...)
}

// Locale matches the browser or API client's language preferences to enabled module
// translations, falling back to DefaultLocale when nothing matches.
func (kit *Kit) Locale(acceptLanguage string) string {
	if kit == nil || kit.assets == nil {
		return assets.FallbackLocale
	}
	if matched, ok := kit.assets.MatchLocaleStrict(acceptLanguage); ok {
		return matched
	}
	return kit.DefaultLocale()
}

// Locales returns the enabled translation locales.
func (kit *Kit) Locales() []string {
	return kit.assets.Locales()
}

// TranslateFunc returns key's text in a locale, or fallback when the key is empty
// or has no translation there.
type Translate func(key, fallback string) string

// RequestLocale honors the route's selected language, including overrides.
// A bare route context may only provide the browser's language header.
func (kit *Kit) RequestLocale(ctx *route.Context) string {
	if ctx != nil {
		if loc := strings.TrimSpace(ctx.Lang()); loc != "" {
			return kit.Locale(loc)
		}
		if req := ctx.Request(); req != nil {
			return kit.Locale(req.Header.Get("Accept-Language"))
		}
	}
	return kit.DefaultLocale()
}

// Translator returns a request-scoped translation function.
func (kit *Kit) Translator(ctx *route.Context) Translate {
	return kit.TranslatorFor(kit.RequestLocale(ctx))
}

// TranslatorFor returns a Translate function for one locale, falling back to
// DefaultLocale and en-US before the caller's fallback string.
func (kit *Kit) TranslatorFor(locale string) Translate {
	return func(key, fallback string) string {
		if text, ok := kit.lookupText(locale, key); ok {
			return text
		}
		return fallback
	}
}
