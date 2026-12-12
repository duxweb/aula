package aula

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"net/http/httputil"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/duxweb/aula/assets"
	wire "github.com/duxweb/aula/plugin"
	"github.com/duxweb/aula/setup"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/ai/tool"
	"github.com/duxweb/runa/auth"
	"github.com/duxweb/runa/event"
	"github.com/duxweb/runa/lock"
	"github.com/duxweb/runa/route"
	"github.com/hashicorp/go-hclog"
	goplugin "github.com/hashicorp/go-plugin"
	"google.golang.org/grpc"
)

// PluginConfig controls installed process modules and their trust roots.
type PluginConfig struct {
	Dir           string
	TrustedKeys   map[string]ed25519.PublicKey
	AllowUnsigned bool
	Database      setup.DatabaseConfig
	CallTimeout   time.Duration
	MaxOpenConns  int
	Market        string
	Values        map[string]any
	ExternalQueue bool
}

type pluginRecord struct {
	Name      string `json:"id"`
	Version   string `json:"version"`
	Enabled   bool   `json:"enabled"`
	LastError string `json:"last_error"`
	Removal   string `json:"-"`
}

func (pluginRecord) Define(schema *oro.SchemaBuilder) {
	schema.Table("aula_plugins")
	schema.NoTenant()
	schema.Field("Name").String().Size(128).Primary()
	schema.Field("Version").String().Size(64)
	schema.Field("Enabled").Bool().Default(true)
	schema.Field("LastError").Text()
	schema.Field("Removal").String().Size(32).Default("")
}

// Plugins enables signed process modules and administrator lifecycle endpoints.
func (app *App) Plugins(config PluginConfig) *App {
	if app.plugins != nil {
		return app
	}
	if config.Dir == "" {
		config.Dir = "plugins"
	}
	if config.CallTimeout <= 0 {
		config.CallTimeout = 30 * time.Second
	}
	if config.MaxOpenConns < 1 {
		config.MaxOpenConns = 5
	}
	app.plugins = &pluginManager{app: app, config: config, running: make(map[string]*pluginProcess)}
	app.kit.plugins = app.plugins
	return app
}

type pluginProcess struct {
	client           *goplugin.Client
	rpc              *wire.Client
	callback         atomic.Pointer[grpc.Server]
	routes           []*route.Route
	listeners        []event.Info
	tools            []string
	dir              string
	menusRegistered  bool
	assetsRegistered bool
	transport        *http.Transport
	done             chan struct{}
	stopOnce         sync.Once
	depends          []string
}

func (process *pluginProcess) stop(ctx context.Context) {
	process.stopOnce.Do(func() {
		if process.done != nil {
			close(process.done)
		}
	})
	if process.transport != nil {
		process.transport.CloseIdleConnections()
	}
	if process.rpc != nil {
		stopCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		_ = process.rpc.Invoke(stopCtx, "stop", nil, nil)
		cancel()
	}
	if process.client != nil {
		process.client.Kill()
	}
	if server := process.callback.Load(); server != nil {
		server.Stop()
	}
	if process.dir != "" {
		_ = os.RemoveAll(process.dir)
	}
}

type pluginManager struct {
	opMu    sync.Mutex
	mu      sync.Mutex
	app     *App
	config  PluginConfig
	running map[string]*pluginProcess
	err     error
}

func (manager *pluginManager) directory() string {
	dir := manager.config.Dir
	if !filepath.IsAbs(dir) && manager.app.kit.setup != nil {
		dir = filepath.Join(manager.app.kit.setup.Root(), dir)
	}
	return dir
}

func (manager *pluginManager) load(ctx context.Context) error {
	if manager.err != nil {
		return manager.err
	}
	if manager.app.kit.setup != nil {
		state, err := manager.app.kit.setup.State()
		if err != nil || state != setup.Ready {
			return err
		}
	}
	if err := os.MkdirAll(manager.directory(), 0o755); err != nil {
		return err
	}
	if err := manager.recoverInstalls(ctx); err != nil {
		return err
	}
	entries, err := os.ReadDir(manager.directory())
	if err != nil {
		return err
	}
	pending := []wire.Manifest{}
	for _, entry := range entries {
		if !entry.IsDir() || !wire.NamePattern.MatchString(entry.Name()) {
			continue
		}
		manifest, err := wire.ReadManifest(filepath.Join(manager.directory(), entry.Name()))
		if err != nil {
			continue
		}
		current, err := manager.app.kit.DB().Use[pluginRecord]().Where("Name", manifest.Name).First(ctx)
		if err != nil {
			return err
		}
		if current == nil {
			if _, err := manager.app.kit.DB().Use[pluginRecord]().Create(ctx, &pluginRecord{Name: manifest.Name, Version: manifest.Version, Enabled: true}); err != nil {
				return err
			}
		} else if !current.Enabled || current.Removal != "" {
			continue
		}
		pending = append(pending, manifest)
	}
	for len(pending) > 0 {
		next := []wire.Manifest{}
		for _, manifest := range pending {
			manager.mu.Lock()
			missing := manager.checkDependencies(manifest)
			manager.mu.Unlock()
			if missing != nil {
				next = append(next, manifest)
				continue
			}
			if err := manager.Enable(ctx, manifest.Name); err != nil {
				manager.app.kit.Logger().ErrorContext(ctx, "Plugin startup failed", "plugin", manifest.Name, "err", err)
			}
		}
		if len(next) == len(pending) {
			for _, manifest := range next {
				err := fmt.Errorf("aula: plugin %s has disabled, missing, or cyclic dependencies", manifest.Name)
				_, _ = manager.app.kit.DB().Use[pluginRecord]().Where("Name", manifest.Name).Update(ctx, oro.Map{"LastError": err.Error()})
				manager.app.kit.Logger().ErrorContext(ctx, "Plugin dependency resolution failed", "plugin", manifest.Name, "err", err)
			}
			break
		}
		pending = next
	}

	return manager.resumeRemovals(ctx)
}

func (manager *pluginManager) database() (setup.DatabaseConfig, error) {
	config := manager.config.Database
	if manager.app.kit.setup != nil {
		var err error
		config, err = manager.app.kit.setup.Database()
		if err != nil {
			return config, err
		}
	}
	if config.Driver != "mysql" && config.Driver != "postgres" && config.Driver != "pgsql" {
		return config, errors.New("aula: process plugins require MySQL or PostgreSQL")
	}
	return config, nil
}

func (manager *pluginManager) Enable(ctx context.Context, name string) error {
	manager.opMu.Lock()
	if err := manager.checkPendingUpgrade(name); err != nil {
		manager.opMu.Unlock()
		return err
	}
	err := manager.enable(ctx, name)
	if err != nil && manager.app.kit.DB() != nil && wire.NamePattern.MatchString(name) {
		_, _ = manager.app.kit.DB().Use[pluginRecord]().Where("Name", name).Update(ctx, oro.Map{"LastError": err.Error()})
	}
	manager.opMu.Unlock()
	if err == nil {
		return manager.app.kit.Events().Emit(ctx, ModuleLoadedEvent, name)
	}
	return err
}

func (manager *pluginManager) enable(ctx context.Context, name string) error {
	if !wire.NamePattern.MatchString(name) {
		return errors.New("aula: invalid plugin name")
	}
	if _, err := manager.database(); err != nil {
		return err
	}
	if err := manager.checkRemoving(ctx, name); err != nil {
		return err
	}
	manager.mu.Lock()
	existing := manager.running[name]
	if existing != nil {
		if !existing.client.Exited() {
			manager.mu.Unlock()
			return nil
		}
		delete(manager.running, name)
	}
	manager.mu.Unlock()
	if existing != nil {
		manager.unregister(name, existing)
		existing.stop(ctx)
	}
	dir := filepath.Join(manager.directory(), name)
	manifest, err := wire.ReadManifest(dir)
	if err != nil {
		return err
	}
	if manifest.Name != name || manager.app.kit.schema.modules[name] != nil {
		return errors.New("aula: plugin name conflicts with its directory or a source module")
	}
	if err := manifest.Verify(dir, manager.config.TrustedKeys, manager.config.AllowUnsigned); err != nil {
		return err
	}
	manager.mu.Lock()
	depErr := manager.checkDependencies(manifest)
	manager.mu.Unlock()
	if depErr != nil {
		return depErr
	}
	if manager.app.kit.DB() == nil {
		return errors.New("aula: database is not configured")
	}
	process, registration, err := manager.start(ctx, dir, manifest, false)
	if err != nil {
		return err
	}
	committed := false
	defer func() {
		if !committed {
			process.stop(context.Background())
		}
	}()
	if err := manager.register(ctx, name, process, registration); err != nil {
		manager.unregister(name, process)
		return err
	}
	_, err = manager.app.kit.DB().Use[pluginRecord]().Upsert(ctx, &pluginRecord{Name: name, Version: manifest.Version, Enabled: true}, oro.ConflictBy("Name").UpdateAll())
	if err != nil {
		manager.unregister(name, process)
		return err
	}
	manager.mu.Lock()
	manager.running[name] = process
	manager.mu.Unlock()
	committed = true
	go manager.watch(name, process)
	return nil
}

func (manager *pluginManager) register(ctx context.Context, name string, process *pluginProcess, registration wire.Registration) error {
	if registration.Network != "unix" && registration.Network != "tcp" {
		return errors.New("aula: invalid plugin HTTP transport")
	}
	if registration.Network == "unix" {
		if filepath.Clean(registration.Address) != filepath.Join(process.dir, "http.sock") {
			return errors.New("aula: plugin socket must be inside its runtime directory")
		}
	} else {
		host, _, err := net.SplitHostPort(registration.Address)
		if err != nil || net.ParseIP(host) == nil || !net.ParseIP(host).IsLoopback() {
			return errors.New("aula: plugin TCP transport must use a loopback address")
		}
	}
	transport := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, registration.Network, registration.Address)
	}}
	process.transport = transport
	proxy := &httputil.ReverseProxy{
		Transport:     transport,
		FlushInterval: -1,
		Rewrite: func(request *httputil.ProxyRequest) {
			request.Out.URL.Scheme, request.Out.URL.Host = "http", "plugin"
			request.Out.Host = "plugin"
			request.Out.Header.Del("Authorization")
			request.Out.Header.Del("Cookie")
			request.Out.Header.Del("X-Aula-Auth")
			request.Out.Header.Set("X-Aula-Plugin-Token", registration.HTTPToken)
			request.SetXForwarded()
		},
		ErrorHandler: func(w http.ResponseWriter, request *http.Request, err error) {
			http.Error(w, "Plugin is unavailable", http.StatusServiceUnavailable)
		},
	}
	for _, item := range registration.Routes {
		if !strings.HasPrefix(item.Name, name+".") {
			return fmt.Errorf("aula: plugin route %q requires its module permission name", item.Name)
		}
		group := manager.app.kit.admin
		path := strings.TrimPrefix(item.Path, "/api/admin")
		if !strings.HasPrefix(item.Path, "/api/admin/") {
			if !strings.HasPrefix(item.Path, "/api/"+name+"/") && !strings.HasPrefix(item.Path, "/"+name+"/") {
				return fmt.Errorf("aula: plugin public route %q must be inside its module path", item.Path)
			}
			group = manager.app.kit.routes.RouteGroup()
			path = item.Path
		} else if item.SkipAuth {
			return errors.New("aula: plugin admin routes must require authentication")
		}
		registered := group.NewRoute(item.Method, path, func(ctx *route.Context) error {
			proxy.ServeHTTP(ctx.Response(), ctx.Request().WithContext(ctx.Context()))
			return nil
		}).Name(item.Name).Summary(item.Summary).Meta("module", name)
		if item.LabelKey != "" {
			registered.Meta("labelKey", item.LabelKey)
		}
		if item.RequireApproval {
			registered.Meta(AdminAPIRequireApproval, true)
		}
		registered.FallbackRoute = item.Fallback
		registered.SchemaDef = item.Schema
		if item.SkipPermission {
			registered.SkipPermission()
		}
		process.routes = append(process.routes, registered)
	}
	assetRoute := manager.app.kit.routes.RouteGroup().NewRoute(http.MethodGet, "/admin/assets/"+name+"/{file...}", func(ctx *route.Context) error {
		if manager.app.frontend != nil && manager.app.frontend.Public != nil && serveAsset(ctx, manager.app.frontend.Public, "admin/assets/"+name+"/"+ctx.Param[string]("file")) {
			return nil
		}
		proxy.ServeHTTP(ctx.Response(), ctx.Request().WithContext(ctx.Context()))
		return nil
	}).SkipDoc()
	process.routes = append(process.routes, assetRoute)
	// Marked first, so a registration rejected halfway is fully withdrawn.
	process.menusRegistered = true
	scoped := manager.app.kit.forModule(name)
	for _, scope := range registration.DataScopes {
		fields := DataScopeFields{Owner: scope.Owner, Department: scope.Department}
		if err := scoped.registerDataScope(scope.Resource, dataScopeResource{plugin: process, fields: fields}); err != nil {
			return err
		}
	}
	pages := slices.Clone(registration.Pages)
	for i := range pages {
		pages[i].Owner = name
	}
	if err := scoped.pages.Add(pages...); err != nil {
		return err
	}
	for _, resource := range registration.Resources {
		if err := scoped.Permissions().Resource(resource.Name, resource.Label, resource.LabelKey); err != nil {
			return err
		}
	}
	if err := scoped.Menus().Add(registration.Menus...); err != nil {
		return err
	}
	if err := manager.app.kit.assets.Register(name, assets.Snapshot(registration.Assets)); err != nil {
		return err
	}
	process.assetsRegistered = true
	// HTTP-dispatched plugin handlers use the same callback authority as RPC handlers.
	proxy.Transport = pluginDispatchTransport{proxy.Transport, process, manager.app.kit.PropagatedKeys()}
	metaByTool := make(map[string]wire.ToolMeta, len(registration.ToolMeta))
	for _, item := range registration.ToolMeta {
		metaByTool[item.Name] = item
	}
	for _, info := range registration.Tools {
		if !strings.HasPrefix(info.Name, name+".") {
			return errors.New("aula: plugin tool names must belong to their module")
		}
		if err := manager.app.kit.tools.Register(tool.Remote{Info: info, Handler: func(ctx context.Context, input json.RawMessage) (json.RawMessage, error) {
			if err := checkPluginPermission(ctx, manager.app.kit, info.Permission); err != nil {
				return nil, err
			}
			data, err := json.Marshal(wire.ToolCall{Name: info.Name, Input: input, Auth: auth.InfoFromContext(ctx)})
			if err != nil {
				return nil, err
			}
			callCtx, cancel := context.WithTimeout(ctx, manager.config.CallTimeout)
			defer cancel()
			return process.delegatedCall(callCtx, "tool", data)
		}}); err != nil {
			return err
		}
		if declared, ok := metaByTool[info.Name]; ok {
			manager.app.kit.SetToolMeta(ToolMeta{
				Name:            info.Name,
				Audience:        ToolAudience(declared.Audience),
				Group:           declared.Group,
				Label:           declared.Label,
				LabelKey:        declared.LabelKey,
				RequireApproval: declared.RequireApproval,
			})
		} else {
			manager.app.kit.SetToolMeta(ToolMeta{Name: info.Name, Audience: ToolAudienceAdmin, Group: name})
		}
		process.tools = append(process.tools, info.Name)
	}
	for _, info := range registration.Listeners {
		if manager.app.kit.sourceEvent(info.Name) || info.Meta["aula.source_only"] == true {
			return errors.New("aula: driver collection events are available only to source modules")
		}
		if info.Meta["aula.request"] == true && (info.Isolated || info.Async || info.Queue != "") {
			return errors.New("aula: request handlers must return results and errors synchronously")
		}
		options := []event.ListenerOption{event.ListenerName(name + "." + info.Listener), event.Priority(info.Priority), event.Meta("plugin", name)}
		for key, value := range info.Meta {
			options = append(options, event.Meta(key, value))
		}
		// An old SDK can discard the business error inside the plugin process.
		// Keep its other capabilities available, but never run this executor.
		if key, scheduled := strings.CutPrefix(info.Name, ScheduleExecuteEventPrefix); scheduled && (info.Isolated || info.Async || info.Queue != "") {
			err := fmt.Errorf("aula: scheduled task %s cannot report execution errors; rebuild plugin %s with the current Aula SDK", key, name)
			manager.app.kit.events.OnRaw(info.Name, func(context.Context, *event.RawEvent) error { return err }, append(options, event.Meta(scheduledExecutorErrorMeta, err.Error()))...)
			process.listeners = append(process.listeners, info)
			continue
		}
		if info.Async && (!manager.config.ExternalQueue || !manager.app.kit.events.HasDispatcher()) {
			return errors.New("aula: plugin queued listeners require an external event dispatcher")
		}
		if info.Isolated {
			options = append(options, event.Isolate())
		}
		if info.Queue != "" {
			options = append(options, event.Queue(info.Queue))
		}
		manager.app.kit.events.OnRaw(info.Name, func(ctx context.Context, item *event.RawEvent) error {
			data, err := json.Marshal(wire.EventCall{Name: info.Name, Listener: info.Listener, Payload: item.Payload, Meta: item.Meta, Auth: auth.InfoFromContext(ctx)})
			if err != nil {
				return err
			}
			callCtx, cancel := context.WithTimeout(ctx, manager.config.CallTimeout)
			defer cancel()
			result, err := process.delegatedCall(callCtx, "event", data)
			if err == nil {
				item.Payload = result
			}
			return err
		}, options...)
		process.listeners = append(process.listeners, info)
	}
	if err := manager.app.kit.events.Freeze(); err != nil {
		return err
	}
	return manager.app.kit.routes.AddRoutes(process.routes...)
}

func (manager *pluginManager) unregister(name string, process *pluginProcess) {
	scopes := manager.app.kit.dataScopes
	scopes.mu.Lock()
	for resource, entry := range scopes.items {
		if entry.plugin == process {
			delete(scopes.items, resource)
		}
	}
	scopes.mu.Unlock()
	manager.app.kit.routes.RemoveRoutes(process.routes...)
	if process.menusRegistered {
		manager.app.kit.menus.RemoveModule(name)
		manager.app.kit.pages.RemoveModule(name)
		manager.app.kit.permissions.removeModule(name)
	}
	if process.assetsRegistered {
		manager.app.kit.assets.Unregister(name)
	}
	for _, info := range process.listeners {
		manager.app.kit.events.Off(info.Name, name+"."+info.Listener)
	}
	for _, name := range process.tools {
		manager.app.kit.tools.Remove(name)
	}
}

func (manager *pluginManager) Disable(ctx context.Context, name string) error {
	manager.opMu.Lock()
	if err := manager.checkPendingUpgrade(name); err != nil {
		manager.opMu.Unlock()
		return err
	}
	if err := manager.checkRemoving(ctx, name); err != nil {
		manager.opMu.Unlock()
		return err
	}
	manager.mu.Lock()
	err := manager.canDisable(name)
	manager.mu.Unlock()
	if err != nil {
		manager.opMu.Unlock()
		return err
	}
	err = manager.disable(ctx, name)
	manager.opMu.Unlock()
	if err != nil {
		return err
	}
	return manager.app.kit.Events().Emit(ctx, ModuleUnloadedEvent, name)
}

func (manager *pluginManager) disable(ctx context.Context, name string) error {
	if manager.app.kit.DB() == nil {
		return errors.New("aula: database is not configured")
	}
	if _, err := manager.app.kit.DB().Use[pluginRecord]().Where("Name", name).Update(ctx, oro.Map{"Enabled": false}); err != nil {
		return err
	}
	manager.stopPlugin(ctx, name)
	return nil
}

func (manager *pluginManager) close(ctx context.Context) {
	manager.opMu.Lock()
	defer manager.opMu.Unlock()
	manager.mu.Lock()
	processes := manager.running
	manager.running = make(map[string]*pluginProcess)
	manager.mu.Unlock()
	for name, process := range processes {
		manager.unregister(name, process)
		process.stop(ctx)
	}
}

func (manager *pluginManager) callback(ctx context.Context, process *pluginProcess, request wire.Request) (json.RawMessage, error) {
	switch request.Method {
	case "event", "tool", "permission", "data_scope":
		bound, release, err := process.callbackContext(ctx, request)
		if err != nil {
			return nil, err
		}
		defer release()
		ctx = bound
	default:
		if request.Context != nil {
			ctx = wire.RestoreContext(ctx, *request.Context)
		}
	}
	switch request.Method {
	case "data_scope":
		var resource string
		if err := json.Unmarshal(request.Data, &resource); err != nil {
			return nil, err
		}
		grant, err := manager.app.kit.resolveDataScope(ctx, resource, process)
		if err != nil {
			return nil, err
		}
		return json.Marshal(grant)
	case "permission":
		var input struct {
			Permission string `json:"permission"`
		}
		if err := json.Unmarshal(request.Data, &input); err != nil {
			return nil, err
		}
		return json.Marshal(checkPluginPermission(ctx, manager.app.kit, input.Permission) == nil)
	case "event":
		var input wire.EventCall
		if err := json.Unmarshal(request.Data, &input); err != nil {
			return nil, err
		}
		if manager.app.kit.sourceEvent(input.Name) {
			return nil, errors.New("aula: driver collection events cannot cross plugin boundaries")
		}
		if key, scheduled := strings.CutPrefix(input.Name, ScheduleExecuteEventPrefix); scheduled {
			if input.Meta == nil {
				input.Meta = map[string]any{}
			}
			if _, ok := input.Meta["plugin"]; !ok {
				input.Meta["plugin"] = true
			}
			err := manager.app.kit.invokeScheduledEvent(ctx, key, &input.Payload, input.Meta)
			return input.Payload, err
		}
		options := []event.EmitOption{event.Meta("plugin", true)}
		for key, value := range input.Meta {
			options = append(options, event.Meta(key, value))
		}
		err := manager.app.kit.events.EmitRaw(ctx, input.Name, &input.Payload, options...)
		return input.Payload, err
	case "config":
		values := manager.app.kit.Config().Values()
		for key, value := range manager.config.Values {
			values[key] = value
		}
		return json.Marshal(values)
	case "storage":
		var input wire.StorageCall
		if err := json.Unmarshal(request.Data, &input); err != nil {
			return nil, err
		}
		value, err := manager.storageCall(ctx, input)
		if err != nil {
			return nil, err
		}
		return json.Marshal(value)
	case "cache":
		var input wire.CacheCall
		if err := json.Unmarshal(request.Data, &input); err != nil {
			return nil, err
		}
		value, err := manager.cacheCall(ctx, input)
		if err != nil {
			return nil, err
		}
		return json.Marshal(value)
	case "log":
		var input wire.LogCall
		if err := json.Unmarshal(request.Data, &input); err != nil {
			return nil, err
		}
		values := make([]any, 0, len(input.Attrs)*2)
		for key, value := range input.Attrs {
			values = append(values, key, value)
		}
		manager.app.kit.Logger().Log(ctx, input.Level, input.Message, values...)
		return json.RawMessage("null"), nil
	case "tool":
		var input wire.ToolCall
		if err := json.Unmarshal(request.Data, &input); err != nil {
			return nil, err
		}
		registered, err := manager.app.kit.Tools().Get(input.Name)
		if err != nil {
			return nil, err
		}
		if err := checkPluginPermission(ctx, manager.app.kit, registered.Permission); err != nil {
			return nil, err
		}
		return registered.Invoke(ctx, input.Input)
	default:
		return nil, fmt.Errorf("aula: unsupported host callback %s", request.Method)
	}
}

func (manager *pluginManager) watch(name string, process *pluginProcess) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-process.done:
			return
		case <-ticker.C:
			if process.client.Exited() {
				manager.cleanupExited(name, process)
				return
			}
		}
	}
}

func (manager *pluginManager) cleanupExited(name string, process *pluginProcess) {
	// Cleanup removes registrations by plugin name and updates its database row.
	// Keep both operations serialized with Enable, which can replace this instance.
	manager.opMu.Lock()
	defer manager.opMu.Unlock()
	manager.mu.Lock()
	current := manager.running[name]
	manager.mu.Unlock()
	if current != process {
		return
	}
	manager.unregister(name, process)
	process.stop(context.Background())
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _ = manager.app.kit.DB().Use[pluginRecord]().Where("Name", name).Update(ctx, oro.Map{"LastError": "Plugin process exited; enable it to restart"})
	manager.mu.Lock()
	delete(manager.running, name)
	manager.mu.Unlock()
}

func (manager *pluginManager) hasExtension(name string) bool {
	files, err := manager.app.kit.assets.FS(name)
	if err != nil {
		return false
	}
	_, err = fs.Stat(files, "ext/index.js")
	return err == nil
}

func (manager *pluginManager) start(ctx context.Context, dir string, manifest wire.Manifest, planOnly bool) (process *pluginProcess, registration wire.Registration, resultErr error) {
	if err := ctx.Err(); err != nil {
		return nil, registration, err
	}
	name := manifest.Name
	database, err := manager.database()
	if err != nil {
		return nil, registration, err
	}
	database.Extensions = manager.app.kit.dbExtensions
	process = &pluginProcess{done: make(chan struct{}), depends: manifest.Depends}
	process.dir, err = os.MkdirTemp("", "aula-p-")
	if err != nil {
		return nil, registration, err
	}
	launched := process
	defer func() {
		if resultErr != nil {
			launched.stop(context.Background())
		}
	}()
	// The go-plugin handshake does not take a context. Cap it at the remaining
	// startup budget so it also honors the rollback deadline.
	startTimeout := manager.config.CallTimeout
	if deadline, ok := ctx.Deadline(); ok {
		startTimeout = min(startTimeout, time.Until(deadline))
		if startTimeout <= 0 {
			return nil, registration, context.DeadlineExceeded
		}
	}
	process.client = goplugin.NewClient(&goplugin.ClientConfig{
		HandshakeConfig:  wire.Handshake,
		Plugins:          map[string]goplugin.Plugin{"module": &wire.RPCPlugin{}},
		Cmd:              exec.Command(filepath.Join(dir, manifest.Binary)),
		AllowedProtocols: []goplugin.Protocol{goplugin.ProtocolGRPC},
		Logger:           hclog.NewNullLogger(),
		StartTimeout:     startTimeout,
	})
	connection, err := process.client.Client()
	if err != nil {
		return nil, registration, err
	}
	value, err := connection.Dispense("module")
	if err != nil {
		return nil, registration, err
	}
	process.rpc = value.(*wire.Client)
	process.rpc.ContextKeys = manager.app.kit.PropagatedKeys()
	brokerID := process.rpc.Broker.NextId()
	go process.rpc.Broker.AcceptAndServe(brokerID, func(options []grpc.ServerOption) *grpc.Server {
		server := grpc.NewServer(append(options, grpc.MaxRecvMsgSize(32<<20), grpc.MaxSendMsgSize(32<<20))...)
		wire.RegisterServer(server, wire.ServiceFunc(func(ctx context.Context, request wire.Request) (json.RawMessage, error) {
			return manager.callback(ctx, launched, request)
		}))
		launched.callback.Store(server)
		return server
	})
	callCtx, cancel := context.WithTimeout(ctx, manager.config.CallTimeout)
	defer cancel()
	values := manager.app.kit.Config().Values()
	for key, value := range manager.config.Values {
		values[key] = value
	}
	if err := manager.app.kit.Locker().With(callCtx, "aula:schema", func(ctx context.Context) error {
		// Startup is not a delegation from the administrator who installed the plugin.
		return process.rpc.Invoke(auth.WithInfo(ctx, nil), "boot", wire.BootConfig{BoundDelegation: true, Name: name, BrokerID: brokerID, Database: database, SocketDir: process.dir, PlanOnly: planOnly, MaxOpenConns: manager.config.MaxOpenConns, ContextKeys: append(slices.Clone(process.rpc.ContextKeys), legacyDispatchScopeKey), Config: values, Disks: manager.app.kit.Storage().Info(), Caches: manager.app.kit.Cache().Info()}, &registration)
	}, lock.AutoRenew(true)); err != nil {
		return nil, registration, err
	}
	if registration.Name != name || !planOnly && registration.HTTPToken == "" {
		return nil, registration, errors.New("aula: plugin returned invalid registration metadata")
	}
	process.rpc.BoundDelegation = registration.BoundDelegation
	return process, registration, nil
}
