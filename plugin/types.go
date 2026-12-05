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
	BoundDelegation bool                 `json:"bound_delegation,omitempty"`
	PlanOnly        bool                 `json:"plan_only"`
	Name            string               `json:"name"`
	BrokerID        uint32               `json:"broker_id"`
	Database        setup.DatabaseConfig `json:"database"`
	SocketDir       string               `json:"socket_dir"`
	MaxOpenConns    int                  `json:"max_open_conns"`
	ContextKeys     []string             `json:"context_keys"`
	Config          map[string]any       `json:"config"`
	Disks           []storage.Info       `json:"disks"`
	Caches          []cache.Info         `json:"caches"`
}

type Route struct {
	Method          string            `json:"method"`
	Path            string            `json:"path"`
	Name            string            `json:"name"`
	Summary         string            `json:"summary,omitempty"`
	LabelKey        string            `json:"label_key,omitempty"`
	SkipAuth        bool              `json:"skip_auth,omitempty"`
	SkipPermission  bool              `json:"skip_permission,omitempty"`
	RequireApproval bool              `json:"require_approval,omitempty"`
	Fallback        bool              `json:"fallback,omitempty"`
	Schema          *route.SchemaInfo `json:"schema,omitempty"`
}

type Registration struct {
	BoundDelegation bool              `json:"bound_delegation,omitempty"`
	Name            string            `json:"name"`
	Network         string            `json:"network"`
	Address         string            `json:"address"`
	HTTPToken       string            `json:"http_token"`
	Routes          []Route           `json:"routes"`
	Menus           []*menu.Item      `json:"menus"`
	Pages           []menu.PageRoute  `json:"pages"`
	DataScopes      []DataScope       `json:"data_scopes,omitempty"`
	Resources       []Resource        `json:"resources"`
	Tools           []tool.Info       `json:"tools"`
	ToolMeta        []ToolMeta        `json:"tool_meta,omitempty"`
	Listeners       []event.Info      `json:"listeners"`
	Assets          map[string][]byte `json:"assets"`
}

// ToolMeta mirrors aula.ToolMeta across the plugin wire boundary without a reverse import.
type ToolMeta struct {
	Name            string `json:"name"`
	Audience        string `json:"audience"`
	Group           string `json:"group"`
	Label           string `json:"label,omitempty"`
	LabelKey        string `json:"label_key,omitempty"`
	RequireApproval bool   `json:"require_approval,omitempty"`
}

// Caller mirrors aula.Caller across the plugin wire boundary without a reverse import.
// A nil Permissions slice adds no caller restriction, while [] grants nothing.
type Caller struct {
	Kind        string         `json:"kind"`
	UID         string         `json:"uid"`
	TenantID    string         `json:"tenant_id,omitempty"`
	AssistantID uint64         `json:"assistant_id,omitempty"`
	SessionID   string         `json:"session_id,omitempty"`
	Permissions []string       `json:"permissions,omitzero"`
	Extra       map[string]any `json:"extra,omitempty"`
}

// DataScope declares model ownership fields used to enforce the host's role policy.
type DataScope struct {
	Resource   string `json:"resource"`
	Owner      string `json:"owner"`
	Department string `json:"department"`
}

// Resource names a group of permissioned routes for a role editor.
type Resource struct {
	Name     string `json:"name"`
	Label    string `json:"label"`
	LabelKey string `json:"label_key,omitempty"`
}

type EventCall struct {
	Name     string          `json:"name"`
	Listener string          `json:"listener,omitempty"`
	Payload  json.RawMessage `json:"payload"`
	Meta     core.Map        `json:"meta,omitempty"`
	Auth     *auth.Info      `json:"auth,omitempty"`
}

type ToolCall struct {
	Name   string          `json:"name"`
	Input  json.RawMessage `json:"input"`
	Auth   *auth.Info      `json:"auth,omitempty"`
	Caller *Caller         `json:"caller,omitempty"`
}
