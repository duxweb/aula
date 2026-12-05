// Package pluginsdk runs an Aula source module as a process plugin.
package pluginsdk

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/duxweb/aula"
	wire "github.com/duxweb/aula/plugin"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/auth"
	"github.com/duxweb/runa/cache"
	"github.com/duxweb/runa/core"
	"github.com/duxweb/runa/event"
	"github.com/duxweb/runa/storage"
	goplugin "github.com/hashicorp/go-plugin"
	"google.golang.org/grpc"
)

// Serve exposes the module using the versioned Aula gRPC handshake.
func Serve(module aula.Module) {
	goplugin.Serve(&goplugin.ServeConfig{
		HandshakeConfig: wire.Handshake,
		Plugins: map[string]goplugin.Plugin{
			"module": &wire.RPCPlugin{NewService: func(broker *goplugin.GRPCBroker) wire.Service {
				return &server{module: module, broker: broker}
			}},
		},
		GRPCServer: func(options []grpc.ServerOption) *grpc.Server {
			return grpc.NewServer(append(options, grpc.MaxRecvMsgSize(32<<20), grpc.MaxSendMsgSize(32<<20))...)
		},
	})
}

type server struct {
	mu     sync.RWMutex
	module aula.Module
	broker *goplugin.GRPCBroker
	host   *wire.Client
	app    *aula.App
	db     *oro.DB
	http   *http.Server
}

func (server *server) Call(ctx context.Context, request wire.Request) (json.RawMessage, error) {
	if request.Context != nil {
		ctx = restoreDelegatedContext(ctx, *request.Context)
	}
	switch request.Method {
	case "boot":
		server.mu.Lock()
		defer server.mu.Unlock()
		if server.app != nil {
			return nil, errors.New("aula plugin: process is already initialized")
		}
		var config wire.BootConfig
		if err := json.Unmarshal(request.Data, &config); err != nil {
			return nil, err
		}
		registration, err := server.boot(ctx, config)
		if err != nil {
			return nil, err
		}
		return json.Marshal(registration)
	case "event":
		server.mu.RLock()
		defer server.mu.RUnlock()
		if server.app == nil {
			return nil, errors.New("aula plugin: process is not initialized")
		}
		var call wire.EventCall
		if err := json.Unmarshal(request.Data, &call); err != nil {
			return nil, err
		}
		if request.Context == nil || request.Context.Delegation == "" {
			if server.host != nil && server.host.BoundDelegation {
				return nil, errors.New("aula plugin: missing event delegation")
			}
			ctx = auth.WithInfo(ctx, call.Auth) // ordinary v1 host dispatch
		}
		err := server.app.Kit().Events().InvokeRawListener(ctx, call.Name, call.Listener, &call.Payload, call.Meta)
		return call.Payload, err
	case "tool":
		server.mu.RLock()
		defer server.mu.RUnlock()
		if server.app == nil {
			return nil, errors.New("aula plugin: process is not initialized")
		}
		var call wire.ToolCall
		if err := json.Unmarshal(request.Data, &call); err != nil {
			return nil, err
		}
		tool, err := server.app.Kit().Tools().Get(call.Name)
		if err != nil {
			return nil, err
		}
		if request.Context == nil || request.Context.Delegation == "" {
			// A legacy host cannot bind a nested callback to a tool caller.
			if server.host != nil && (server.host.BoundDelegation || call.Caller != nil) {
				return nil, errors.New("aula plugin: missing tool delegation")
			}
			ctx = auth.WithInfo(ctx, call.Auth)
			if call.Caller != nil {
				ctx = aula.WithCaller(ctx, aula.Caller(*call.Caller))
			}
		}
		if err := server.app.Kit().Auth().Checker().Check(ctx, auth.InfoFromContext(ctx), tool.Permission); err != nil {
			return nil, err
		}
		return tool.Invoke(ctx, call.Input)
	case "stop":
		server.mu.Lock()
		defer server.mu.Unlock()
		if server.http != nil {
			_ = server.http.Shutdown(ctx)
		}
		var failures []error
		if server.app != nil {
			failures = append(failures, server.app.Runa().Shutdown(ctx))
		}
		if server.db != nil {
			failures = append(failures, server.db.Close(ctx))
		}
		return json.RawMessage("null"), errors.Join(failures...)
	default:
		return nil, fmt.Errorf("aula plugin: unknown method %s", request.Method)
	}
}

func (server *server) boot(ctx context.Context, config wire.BootConfig) (wire.Registration, error) {
	registration := wire.Registration{BoundDelegation: config.BoundDelegation, Name: config.Name, Assets: make(map[string][]byte)}
	pluggable, ok := server.module.(aula.PluggableModule)
	if !ok || !pluggable.Pluggable() || server.module.Name() != config.Name {
		return registration, errors.New("aula plugin: module must declare Pluggable and match the manifest name")
	}
	connection, err := server.broker.Dial(config.BrokerID)
	if err != nil {
		return registration, err
	}
	server.host = &wire.Client{Connection: connection, ContextKeys: config.ContextKeys, BoundDelegation: config.BoundDelegation, CallbackCaller: callbackCaller}
	database, err := aula.OpenDatabase(ctx, "", config.Database)
	if err != nil {
		connection.Close()
		return registration, err
	}
	server.db = database
	sqlDB, err := database.SQLDB()
	if err != nil {
		return registration, err
	}
	if config.MaxOpenConns < 1 {
		config.MaxOpenConns = 5
	}
	sqlDB.SetMaxOpenConns(config.MaxOpenConns)
	sqlDB.SetMaxIdleConns(1)
	app := aula.New().Database(database)
	app.Kit().ContextKeys(config.ContextKeys...)
	for key, value := range config.Config {
		_ = app.Kit().Config().Set(key, value)
	}
	for _, disk := range config.Disks {
		name := "host:" + disk.Name
		app.Kit().Storage().RegisterDriver(name, &remoteStorage{host: server.host, disk: disk.Name})
		options := []storage.DiskOption{storage.Use(name)}
		if disk.Public {
			options = append(options, storage.Public())
		}
		app.Kit().Storage().Disk(disk.Name, options...)
	}
	for _, pool := range config.Caches {
		name := "host:" + pool.Name
		app.Kit().Cache().RegisterDriver(name, &remoteCache{host: server.host, pool: pool.Name})
		app.Kit().Cache().Cache(pool.Name, cache.Use(name), cache.TTL(pool.TTL))
	}
	app.Kit().SetLogger(slog.New(&remoteLog{host: server.host}))
	server.app = app
	app.Kit().Auth().Auth("default", auth.AuthFunc(func(value any) (*auth.Info, error) {
		ctx := value.(auth.Context)
		if value, ok := ctx.(interface{ Context() context.Context }); ok {
			if info := auth.InfoFromContext(value.Context()); info != nil {
				return info, nil
			}
		}
		return nil, auth.ErrNoCredentials{}
	}))
	app.Kit().Auth().Permission(auth.PermissionFunc(func(value any, info *auth.Info, permission string) error {
		callCtx, ok := value.(context.Context)
		if !ok {
			if request, ok := value.(interface{ Context() context.Context }); ok {
				callCtx = request.Context()
			} else {
				callCtx = context.Background()
			}
		}
		var allowed bool
		err := server.host.Invoke(callCtx, "permission", map[string]any{"permission": permission, "auth": info}, &allowed)
		if err != nil {
			return err
		}
		if !allowed {
			return errors.New("aula plugin: permission denied")
		}
		return nil
	}))
	if err := app.Kit().SetDataScopeResolver(func(ctx context.Context, resource string) (aula.DataScopeGrant, error) {
		var grant aula.DataScopeGrant
		err := server.host.Invoke(ctx, "data_scope", resource, &grant)
		return grant, err
	}); err != nil {
		return registration, err
	}
	app.Kit().SetEventTransport(func(ctx context.Context, name string, payload *json.RawMessage, options ...event.EmitOption) error {
		settings := event.EmitOptions{Meta: core.Map{}}
		for _, option := range options {
			if option != nil {
				option.ApplyEventEmit(&settings)
			}
		}
		envelope, err := json.Marshal(wire.EventCall{Name: name, Payload: *payload, Meta: settings.Meta, Auth: auth.InfoFromContext(ctx)})
		if err != nil {
			return err
		}
		data, err := server.host.Call(ctx, wire.Request{Method: "event", Data: envelope})
		if err == nil {
			*payload = data
		}
		return err
	})
	app.AutoSync(!config.PlanOnly).Module(loadedModule{Module: server.module, planOnly: config.PlanOnly})
	if err := app.Freeze(ctx); err != nil {
		return registration, err
	}
	if config.PlanOnly {
		changes, err := app.SyncPlan(ctx)
		if err != nil {
			return registration, err
		}
		for _, change := range changes {
			if change.Kind == oro.SchemaUnsafeChange {
				return registration, fmt.Errorf("aula plugin: unsafe schema change on %s.%s", change.Table.Name, change.Column.ColumnName)
			}
		}
		return registration, nil
	}
	collectModuleRegistration(app, &registration, config.Name)
	filesystem, err := app.Kit().AssetRegistry().FS(config.Name)
	if err == nil {
		if err := fs.WalkDir(filesystem, ".", func(name string, item fs.DirEntry, walkErr error) error {
			if walkErr != nil || item.IsDir() {
				return walkErr
			}
			if strings.HasPrefix(name, "locales/") {
				data, err := fs.ReadFile(filesystem, name)
				if err != nil {
					return err
				}
				if len(data) > 1<<20 {
					return errors.New("aula plugin: locale file exceeds 1 MiB")
				}
				registration.Assets[name] = data
			}
			if name == "ext/index.js" {
				registration.Assets[name] = []byte{}
			}
			return nil
		}); err != nil {
			return registration, err
		}
	}
	token := make([]byte, 32)
	if _, err := rand.Read(token); err != nil {
		return registration, err
	}
	registration.HTTPToken = base64.RawURLEncoding.EncodeToString(token)
	registration.Network, registration.Address = "unix", filepath.Join(config.SocketDir, "http.sock")
	if runtime.GOOS == "windows" {
		registration.Network, registration.Address = "tcp", "127.0.0.1:0"
	}
	listener, err := net.Listen(registration.Network, registration.Address)
	if err != nil {
		return registration, err
	}
	if registration.Network == "unix" {
		if err := os.Chmod(registration.Address, 0o600); err != nil {
			listener.Close()
			return registration, err
		}
	}
	registration.Address = listener.Addr().String()
	handler, err := app.Kit().RouteRegistry().Build()
	if err != nil {
		listener.Close()
		return registration, err
	}
	server.http = &http.Server{ReadHeaderTimeout: 10 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		if subtle.ConstantTimeCompare([]byte(request.Header.Get("X-Aula-Plugin-Token")), []byte(registration.HTTPToken)) != 1 {
			http.Error(w, "Plugin transport authentication failed", http.StatusUnauthorized)
			return
		}
		encoded, err := base64.RawStdEncoding.DecodeString(request.Header.Get("X-Aula-Context"))
		if err != nil {
			http.Error(w, "Invalid plugin request context", http.StatusBadRequest)
			return
		}
		var carried wire.ContextData
		if err := json.Unmarshal(encoded, &carried); err != nil {
			http.Error(w, "Invalid plugin request context", http.StatusBadRequest)
			return
		}
		request = request.WithContext(restoreDelegatedContext(request.Context(), carried))
		prefix := "/admin/assets/" + config.Name + "/"
		if strings.HasPrefix(request.URL.Path, prefix) && filesystem != nil {
			name := strings.TrimPrefix(request.URL.Path, prefix)
			info, err := fs.Stat(filesystem, name)
			if err != nil || !fs.ValidPath(name) || info.IsDir() {
				http.NotFound(w, request)
				return
			}
			http.ServeFileFS(w, request, filesystem, name)
			return
		}
		handler.ServeHTTP(w, request)
	})}
	go func() { _ = server.http.Serve(listener) }()
	return registration, nil
}

// The host resolves dependencies; schema inspection skips business boot hooks.
type loadedModule struct {
	aula.Module
	planOnly bool
}

func (module loadedModule) Init(ctx context.Context, kit *aula.Kit) error {
	if value, ok := module.Module.(aula.ModuleInitializer); ok {
		return value.Init(ctx, kit)
	}
	return nil
}
func (module loadedModule) Boot(ctx context.Context, kit *aula.Kit) error {
	if !module.planOnly {
		if value, ok := module.Module.(aula.ModuleBooter); ok {
			return value.Boot(ctx, kit)
		}
	}
	return nil
}
func collectModuleRegistration(app *aula.App, registration *wire.Registration, name string) {
	for _, item := range app.Kit().RouteRegistry().Routes() {
		// Skip host-owned routes created by aula.New(); plugins export only their own routes.
		if core.Cast[string](item.MetaData["module"]) == "aula" || item.RouteName == "aula.dictionary.options" || item.RouteName == "aula.realtime" {
			continue
		}
		authValue, authSet := item.MetaData["auth"].(bool)
		canValue, canSet := item.MetaData["can"].(bool)
		registration.Routes = append(registration.Routes, wire.Route{
			RequireApproval: item.MetaAs[bool](aula.AdminAPIRequireApproval),
			Method:          item.Method, Path: item.Path, Name: item.RouteName, Summary: item.SummaryText, LabelKey: core.Cast[string](item.MetaData["labelKey"]),
			SkipAuth: authSet && !authValue, SkipPermission: canSet && !canValue, Schema: item.SchemaDef, Fallback: item.FallbackRoute,
		})
	}
	registration.Menus = app.Kit().MenuRegistry().Items()
	for _, page := range app.Kit().PageRegistry().List() {
		// Aula's own pages belong to the host.
		if page.Owner == name {
			registration.Pages = append(registration.Pages, page)
		}
	}
	for _, resource := range app.Kit().Permissions().Resources() {
		if resource.Module == name {
			registration.Resources = append(registration.Resources, wire.Resource{Name: resource.Name, Label: resource.Label, LabelKey: resource.LabelKey})
		}
	}
	for _, resource := range app.Kit().DataScopeResources() {
		fields, ok := app.Kit().DataScopeFields(resource)
		if ok && strings.HasPrefix(resource, name+".") {
			registration.DataScopes = append(registration.DataScopes, wire.DataScope{Resource: resource, Owner: fields.Owner, Department: fields.Department})
		}
	}
	for _, info := range app.Kit().Tools().List() {
		meta := app.Kit().ToolMeta(info.Name)
		if meta.System {
			continue
		}
		registration.Tools = append(registration.Tools, info)
		registration.ToolMeta = append(registration.ToolMeta, wire.ToolMeta{
			Name:            meta.Name,
			Audience:        string(meta.Audience),
			Group:           meta.Group,
			Label:           meta.Label,
			LabelKey:        meta.LabelKey,
			RequireApproval: meta.RequireApproval,
		})
	}
	publishName := aula.RealtimePublish.Name()
	for _, info := range app.Kit().Events().Info() {
		if info.Name == publishName {
			continue
		}
		registration.Listeners = append(registration.Listeners, info)
	}
}

func (module loadedModule) Shutdown(ctx context.Context, kit *aula.Kit) error {
	if !module.planOnly {
		if value, ok := module.Module.(aula.ModuleShutdown); ok {
			return value.Shutdown(ctx, kit)
		}
	}
	return nil
}
