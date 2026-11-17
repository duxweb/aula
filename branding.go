package aula

import (
	"context"
	"maps"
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
