package aula

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/duxweb/aula/setup"
	"github.com/duxweb/runa/auth"
	"github.com/duxweb/runa/event"
)

// AppConfigContributor adds options to the admin app configuration for one
// request, such as the assistant panel while AI is switched on. can reports
// whether the reader holds a permission. A nil or empty result adds nothing.
type AppConfigContributor func(ctx context.Context, can func(permission string) bool) map[string]any

// AppConfigInput is the payload modules add app options to: the reader, and
// the options so far.
type AppConfigInput struct {
	Auth *auth.Info     `json:"auth,omitempty"`
	App  map[string]any `json:"app"`
}

// AppConfigEvent collects the admin app options for one reader.
const AppConfigEvent = "aula.app.config"

// PageTransform rewrites a module's page file as it is served to one reader,
// for a page assembled from other modules' parts. can reports whether the
// reader holds a permission.
type PageTransform func(ctx context.Context, page []byte, can func(permission string) bool) ([]byte, error)

type frontendExtensions struct {
	baseURL    string
	mu         sync.RWMutex
	app        int
	transforms map[string]PageTransform
}

// TransformPage rewrites one of the current module's asset files, such as
// "pages/settings.json", each time it is served.
func (kit *Kit) TransformPage(name string, transform PageTransform) error {
	if kit.module == "" || name == "" || transform == nil {
		return errors.New("aula: a page transform needs a module, a file and a function")
	}
	kit.frontendExtensions.mu.Lock()
	defer kit.frontendExtensions.mu.Unlock()
	key := kit.module + "/" + name
	if _, exists := kit.frontendExtensions.transforms[key]; exists {
		return fmt.Errorf("aula: %s already has a transform", key)
	}
	kit.frontendExtensions.transforms[key] = transform
	return nil
}

func (kit *Kit) pageTransform(module, name string) PageTransform {
	kit.frontendExtensions.mu.RLock()
	defer kit.frontendExtensions.mu.RUnlock()
	return kit.frontendExtensions.transforms[module+"/"+name]
}

// AppConfig adds a contributor to the admin app configuration. It listens
// on AppConfigEvent, so a plugin process contributes the same way; can asks
// the host about the reader's permissions.
func (kit *Kit) AppConfig(contributor AppConfigContributor) {
	if contributor == nil {
		return
	}
	kit.frontendExtensions.mu.Lock()
	kit.frontendExtensions.app++
	name := fmt.Sprintf("%s.app.config.%d", kit.module, kit.frontendExtensions.app)
	kit.frontendExtensions.mu.Unlock()
	kit.Events().On(AppConfigEvent, func(ctx context.Context, item *event.EventOf[*AppConfigInput]) error {
		input := item.Payload
		if input == nil {
			return nil
		}
		can := func(permission string) bool { return kit.Auth().Checker().Check(ctx, input.Auth, permission) == nil }
		for key, value := range contributor(ctx, can) {
			if input.App == nil {
				input.App = map[string]any{}
			}
			input.App[key] = value
		}
		return nil
	}, event.ListenerName(name))
}

// appConfig asks every module for its options for reader and merges them over app.
func (kit *Kit) appConfig(ctx context.Context, app map[string]any, reader *auth.Info) error {
	input := &AppConfigInput{Auth: reader, App: map[string]any{}}
	if err := kit.Events().Emit(ctx, AppConfigEvent, input); err != nil {
		return err
	}
	for key, value := range input.App {
		app[key] = value
	}
	return nil
}

// ready reports whether the application is installed; module additions to
// the admin stay out of the installer.
func (kit *Kit) ready() bool {
	if kit.setup == nil {
		return true
	}
	state, err := kit.setup.State()
	return err == nil && state == setup.Ready
}
