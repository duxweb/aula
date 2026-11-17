package aula

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/duxweb/aula/market"
	wire "github.com/duxweb/aula/plugin"
	"github.com/duxweb/runa/route"
)

// install validates a package before stopping an existing version.
func (manager *pluginManager) install(ctx context.Context, reader io.Reader) (wire.Manifest, error) {
	return manager.installExpected(ctx, reader, "", "")
}

func (manager *pluginManager) installExpected(ctx context.Context, reader io.Reader, name, version string) (wire.Manifest, error) {
	if _, err := manager.database(); err != nil {
		return wire.Manifest{}, err
	}
	if err := os.MkdirAll(manager.directory(), 0o755); err != nil {
		return wire.Manifest{}, err
	}
	stage, err := os.MkdirTemp(manager.directory(), ".install-")
	if err != nil {
		return wire.Manifest{}, err
	}
	defer os.RemoveAll(stage)
	if err := wire.Extract(io.LimitReader(reader, 128<<20), stage, 256<<20); err != nil {
		return wire.Manifest{}, err
	}
	manifest, err := wire.ReadManifest(stage)
	if err != nil {
		return manifest, err
	}
	if err := manifest.Verify(stage, manager.config.TrustedKeys, manager.config.AllowUnsigned); err != nil {
		return manifest, err
	}
	if name != "" && (manifest.Name != name || manifest.Version != version) {
		return manifest, errors.New("aula: downloaded plugin does not match the selected market entry")
	}
	manager.mu.Lock()
	defer manager.mu.Unlock()
	if err := manager.checkDependencies(manifest); err != nil {
		return manifest, err
	}
	preview, _, err := manager.start(ctx, stage, manifest, true)
	if err != nil {
		return manifest, err
	}
	preview.stop(context.WithoutCancel(ctx))
	if manager.app.kit.schema.modules[manifest.Name] != nil {
		return manifest, errors.New("aula: a source module already uses this name")
	}
	target := filepath.Join(manager.directory(), manifest.Name)
	backup := stage + "-previous"
	current, err := manager.app.kit.DB().Use[pluginRecord]().Where("Name", manifest.Name).First(ctx)
	if err != nil {
		return manifest, err
	}
	wasEnabled := current != nil && current.Enabled
	if _, err := os.Lstat(target); err == nil {
		if err := manager.disable(ctx, manifest.Name); err != nil {
			return manifest, err
		}
		if err := os.Rename(target, backup); err != nil {
			if wasEnabled {
				_ = manager.enable(ctx, manifest.Name)
			}
			return manifest, err
		}
	} else if !os.IsNotExist(err) {
		return manifest, err
	}
	if err := os.Rename(stage, target); err != nil {
		if _, restoreErr := os.Stat(backup); restoreErr == nil {
			_ = os.Rename(backup, target)
		}
		if wasEnabled {
			_ = manager.enable(ctx, manifest.Name)
		}
		return manifest, err
	}
	if err := manager.enable(ctx, manifest.Name); err != nil {
		_ = os.RemoveAll(target)
		if _, restoreErr := os.Stat(backup); restoreErr == nil {
			_ = os.Rename(backup, target)
		}
		if wasEnabled {
			_ = manager.enable(ctx, manifest.Name)
		}
		return manifest, err
	}
	if err := os.RemoveAll(backup); err != nil {
		return manifest, err
	}
	return manifest, nil
}

func (manager *pluginManager) installRoutes() {
	admin := manager.app.kit.admin
	admin.Post("/plugins/install", func(ctx *route.Context) error {
		before := manager.app.kit.assets.ExtensionURLs("/admin/assets")
		ctx.Request().Body = http.MaxBytesReader(ctx.Response(), ctx.Request().Body, 128<<20)
		if err := ctx.Request().ParseMultipartForm(8 << 20); err != nil {
			return ctx.Error(http.StatusBadRequest, "A plugin tar.gz package is required")
		}
		if ctx.Request().MultipartForm != nil {
			defer ctx.Request().MultipartForm.RemoveAll()
		}
		file, _, err := ctx.Request().FormFile("file")
		if err != nil {
			return ctx.Error(http.StatusBadRequest, "A plugin package is required")
		}
		defer file.Close()
		manifest, err := manager.install(ctx.Context(), file)
		if err != nil {
			return ctx.Error(http.StatusBadRequest, err)
		}
		return ctx.JSON(map[string]any{"data": map[string]any{"id": manifest.Name, "version": manifest.Version, "reload": manager.hasExtension(manifest.Name) || containsExtension(before, manifest.Name)}})
	}).Name("aula.plugin.install").Summary("Install or upgrade a signed plugin package")
	admin.Delete("/plugins/{name}", func(ctx *route.Context) error {
		name := ctx.Param[string]("name")
		reload := manager.hasExtension(name)
		if !wire.NamePattern.MatchString(name) {
			return ctx.Error(http.StatusBadRequest, "Invalid plugin name")
		}
		manager.mu.Lock()
		defer manager.mu.Unlock()
		if err := manager.canDisable(name); err != nil {
			return ctx.Error(http.StatusConflict, err)
		}
		if err := manager.disable(ctx.Context(), name); err != nil {
			return err
		}
		if err := os.RemoveAll(filepath.Join(manager.directory(), name)); err != nil {
			return err
		}
		if _, err := manager.app.kit.DB().Use[pluginRecord]().Where("Name", name).Delete(ctx.Context()); err != nil {
			return err
		}
		return ctx.JSON(map[string]any{"data": map[string]bool{"ok": true, "reload": reload}})
	}).Name("aula.plugin.delete").Summary("Uninstall a plugin while retaining its business tables")
	admin.Get("/plugins/market", func(ctx *route.Context) error {
		items, err := market.Load(ctx.Context(), manager.config.Market)
		if err != nil {
			return err
		}
		rows := make([]map[string]any, 0, len(items))
		for _, item := range items {
			rows = append(rows, map[string]any{"name": item.Name, "description": item.Description, "path": item.Path, "version": item.Version, "plugin_available": item.DownloadURL() != ""})
		}
		return ctx.JSON(map[string]any{"data": rows})
	}).Name("aula.plugin.market").Summary("Read the module and plugin index")
	admin.Post("/plugins/market/install", func(ctx *route.Context) error {
		before := manager.app.kit.assets.ExtensionURLs("/admin/assets")
		input, err := ctx.Input[struct {
			Name    string `json:"name"`
			Version string `json:"version"`
		}]()
		if err != nil {
			return err
		}
		entries, err := market.Load(ctx.Context(), manager.config.Market)
		if err != nil {
			return err
		}
		location := ""
		for _, entry := range entries {
			if entry.Name == input.Name && entry.Version == input.Version {
				location = entry.DownloadURL()
				break
			}
		}
		if location == "" {
			return ctx.Error(http.StatusBadRequest, "No plugin package is available for this version and platform")
		}
		if !strings.HasPrefix(location, "http://") && !strings.HasPrefix(location, "https://") {
			return ctx.Error(http.StatusBadRequest, "Plugin downloads require an HTTP or HTTPS URL")
		}
		request, err := http.NewRequestWithContext(ctx.Context(), http.MethodGet, location, nil)
		if err != nil {
			return err
		}
		response, err := (&http.Client{Timeout: 2 * time.Minute}).Do(request)
		if err != nil {
			return err
		}
		defer response.Body.Close()
		if response.StatusCode != 200 {
			return fmt.Errorf("aula: plugin download returned HTTP %d", response.StatusCode)
		}
		manifest, err := manager.installExpected(ctx.Context(), response.Body, input.Name, input.Version)
		if err != nil {
			return ctx.Error(http.StatusBadRequest, err)
		}
		return ctx.JSON(map[string]any{"data": map[string]any{"id": manifest.Name, "version": manifest.Version, "reload": manager.hasExtension(manifest.Name) || containsExtension(before, manifest.Name)}})
	}).Name("aula.plugin.market.install").Summary("Install a signed plugin from the configured index")
}

func containsExtension(urls []string, name string) bool {
	for _, value := range urls {
		if value == "/admin/assets/"+name+"/ext/index.js" {
			return true
		}
	}
	return false
}
