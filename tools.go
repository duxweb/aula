package aula

import (
	"reflect"
	"sort"
	"strings"
	"sync"
)

// ToolAudience controls which assistant types may select and execute a tool.
type ToolAudience string

const (
	// ToolAudienceAdmin restricts the tool to admin assistants (default for legacy registrations).
	ToolAudienceAdmin ToolAudience = "admin"
	// ToolAudienceUser restricts the tool to end-user assistants.
	ToolAudienceUser ToolAudience = "user"
	// ToolAudienceBoth exposes the tool to both admin and user assistants.
	ToolAudienceBoth ToolAudience = "both"
)

// Matches reports whether this audience is allowed for an assistant of kind ("admin" or "user").
func (a ToolAudience) Matches(assistantType string) bool {
	switch normalizeAudience(a) {
	case ToolAudienceBoth:
		return true
	case ToolAudienceUser:
		return assistantType == "user"
	default:
		return assistantType != "user"
	}
}

func normalizeAudience(a ToolAudience) ToolAudience {
	switch strings.ToLower(strings.TrimSpace(string(a))) {
	case string(ToolAudienceUser):
		return ToolAudienceUser
	case string(ToolAudienceBoth):
		return ToolAudienceBoth
	default:
		return ToolAudienceAdmin
	}
}

// ToolMeta describes presentation, visibility and approval requirements for a registered tool.
type ToolMeta struct {
	Name     string       `json:"name"`
	Audience ToolAudience `json:"audience"`
	Group    string       `json:"group"`
	Label    string       `json:"label,omitempty"`
	LabelKey string       `json:"label_key,omitempty"`
	System   bool         `json:"system,omitempty"`
	// RequireApproval makes a write tool wait for confirmation in every assistant mode.
	RequireApproval bool `json:"require_approval,omitempty"`
}

type toolCatalog struct {
	mu    sync.RWMutex
	items map[string]ToolMeta
}

func newToolCatalog() *toolCatalog {
	return &toolCatalog{items: map[string]ToolMeta{}}
}

func (c *toolCatalog) set(meta ToolMeta) {
	if meta.Name == "" {
		return
	}
	meta.Audience = normalizeAudience(meta.Audience)
	if strings.TrimSpace(meta.Group) == "" {
		meta.Group = defaultToolGroup(meta.Name)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.items[meta.Name] = meta
}

func (c *toolCatalog) get(name string) ToolMeta {
	c.mu.RLock()
	meta, ok := c.items[name]
	c.mu.RUnlock()
	if ok {
		return meta
	}
	return ToolMeta{
		Name:     name,
		Audience: ToolAudienceAdmin,
		Group:    defaultToolGroup(name),
	}
}

func defaultToolGroup(name string) string {
	if head, _, ok := strings.Cut(name, "."); ok && head != "" {
		return head
	}
	return "general"
}

func extractToolName(definition any) string {
	if definition == nil {
		return ""
	}
	v := reflect.ValueOf(definition)
	for v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return ""
		}
		v = v.Elem()
	}
	if v.Kind() != reflect.Struct {
		return ""
	}
	if field := v.FieldByName("Name"); field.IsValid() && field.Kind() == reflect.String {
		return strings.TrimSpace(field.String())
	}
	if info := v.FieldByName("Info"); info.IsValid() && info.Kind() == reflect.Struct {
		if field := info.FieldByName("Name"); field.IsValid() && field.Kind() == reflect.String {
			return strings.TrimSpace(field.String())
		}
	}
	return ""
}

// RegisterTool registers a tool in Runa's shared registry and records its Aula metadata.
func (kit *Kit) RegisterTool(definition any, meta ...ToolMeta) error {
	if err := kit.tools.Register(definition); err != nil {
		return err
	}
	var item ToolMeta
	if len(meta) > 0 {
		item = meta[0]
	}
	if item.Name == "" {
		item.Name = extractToolName(definition)
	}
	if item.Group == "" && kit.module != "" {
		item.Group = kit.module
	}
	if item.Name != "" {
		kit.toolMeta.set(item)
	}
	if kit.assets != nil {
		kit.assets.InvalidateLocales()
	}
	return nil
}

// SetToolMeta updates or attaches Aula metadata for an already-registered tool.
func (kit *Kit) SetToolMeta(meta ToolMeta) {
	if meta.Group == "" && kit.module != "" {
		meta.Group = kit.module
	}
	kit.toolMeta.set(meta)
	if kit.assets != nil {
		kit.assets.InvalidateLocales()
	}
}

// ToolMeta returns the resolved metadata for a tool, defaulting to admin audience and prefix group.
func (kit *Kit) ToolMeta(name string) ToolMeta {
	return kit.toolMeta.get(name)
}

// ListToolMeta returns resolved metadata for every tool currently registered on this Kit.
func (kit *Kit) ListToolMeta() []ToolMeta {
	registered := kit.tools.List()
	result := make([]ToolMeta, 0, len(registered))
	for _, info := range registered {
		result = append(result, kit.toolMeta.get(info.Name))
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Group != result[j].Group {
			return result[i].Group < result[j].Group
		}
		return result[i].Name < result[j].Name
	})
	return result
}
