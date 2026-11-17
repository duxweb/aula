package plugin

import (
	"encoding/json"

	"github.com/duxweb/aula/menu"
	"github.com/duxweb/aula/setup"
	"github.com/duxweb/runa/ai/tool"
	"github.com/duxweb/runa/auth"
	"github.com/duxweb/runa/cache"
	"github.com/duxweb/runa/core"
	"github.com/duxweb/runa/event"
	"github.com/duxweb/runa/route"
	"github.com/duxweb/runa/storage"
)

type BootConfig struct {
	PlanOnly     bool                 `json:"plan_only"`
	Name         string               `json:"name"`
	BrokerID     uint32               `json:"broker_id"`
	Database     setup.DatabaseConfig `json:"database"`
	SocketDir    string               `json:"socket_dir"`
	MaxOpenConns int                  `json:"max_open_conns"`
	ContextKeys  []string             `json:"context_keys"`
	Config       map[string]any       `json:"config"`
	Disks        []storage.Info       `json:"disks"`
	Caches       []cache.Info         `json:"caches"`
}

type Route struct {
	Method         string            `json:"method"`
	Path           string            `json:"path"`
	Name           string            `json:"name"`
	Summary        string            `json:"summary,omitempty"`
	SkipAuth       bool              `json:"skip_auth,omitempty"`
	SkipPermission bool              `json:"skip_permission,omitempty"`
	Fallback       bool              `json:"fallback,omitempty"`
	Schema         *route.SchemaInfo `json:"schema,omitempty"`
}

type Registration struct {
	Name      string            `json:"name"`
	Network   string            `json:"network"`
	Address   string            `json:"address"`
	HTTPToken string            `json:"http_token"`
	Routes    []Route           `json:"routes"`
	Menus     []*menu.Item      `json:"menus"`
	Tools     []tool.Info       `json:"tools"`
	Listeners []event.Info      `json:"listeners"`
	Assets    map[string][]byte `json:"assets"`
}

type EventCall struct {
	Name     string          `json:"name"`
	Listener string          `json:"listener,omitempty"`
	Payload  json.RawMessage `json:"payload"`
	Meta     core.Map        `json:"meta,omitempty"`
	Auth     *auth.Info      `json:"auth,omitempty"`
}

type ToolCall struct {
	Name  string          `json:"name"`
	Input json.RawMessage `json:"input"`
	Auth  *auth.Info      `json:"auth,omitempty"`
}
