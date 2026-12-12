package aula

// SkillSummary describes an installed skill exposed to optional extension markets.
type SkillSummary struct {
	ID          uint64 `json:"id"`
	Slug        string `json:"slug"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Version     string `json:"version,omitempty"`
	SourceType  string `json:"source_type,omitempty"`
	SourceURL   string `json:"source_url,omitempty"`
	SourceRef   string `json:"source_ref,omitempty"`
	Enabled     bool   `json:"enabled"`
}

// SkillFileInput carries a single pure-text reference or template file inside a skill package.
type SkillFileInput struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

// SkillInstallInput installs or updates a pure-text skill package through the AI module.
type SkillInstallInput struct {
	Slug        string           `json:"slug"`
	Name        string           `json:"name"`
	Description string           `json:"description,omitempty"`
	Content     string           `json:"content"`
	InjectMode  string           `json:"inject_mode,omitempty"`
	Icon        string           `json:"icon,omitempty"`
	Color       string           `json:"color,omitempty"`
	SourceType  string           `json:"source_type,omitempty"`
	SourceURL   string           `json:"source_url,omitempty"`
	SourceRef   string           `json:"source_ref,omitempty"`
	Version     string           `json:"version,omitempty"`
	Files       []SkillFileInput `json:"files,omitempty"`
	Overwrite   bool             `json:"overwrite,omitempty"`
}

// SkillURLImportInput imports and installs a pure-text skill package from a URL or GitHub repo.
type SkillURLImportInput struct {
	ExpectedSlug string `json:"expected_slug,omitempty"`
	URL          string `json:"url"`
	Token        string `json:"token,omitempty"`
	Overwrite    bool   `json:"overwrite,omitempty"`
}

// SkillInstallResult reports the saved skill and any skipped executable scripts.
type SkillInstallResult struct {
	ID             uint64   `json:"id"`
	Slug           string   `json:"slug"`
	Name           string   `json:"name"`
	Version        string   `json:"version,omitempty"`
	Updated        bool     `json:"updated"`
	SkippedScripts []string `json:"skipped_scripts,omitempty"`
}

// MCPServerSummary describes a configured remote MCP server.
type MCPServerSummary struct {
	ID        uint64 `json:"id"`
	Name      string `json:"name"`
	Transport string `json:"transport"`
	Endpoint  string `json:"endpoint"`
	Enabled   bool   `json:"enabled"`
	ToolCount int    `json:"tool_count"`
}

// MCPServerInstallInput installs or updates a remote HTTP/SSE MCP server through the AI module.
type MCPServerInstallInput struct {
	Name       string            `json:"name"`
	Transport  string            `json:"transport,omitempty"`
	Endpoint   string            `json:"endpoint"`
	Headers    map[string]string `json:"headers,omitempty"`
	TimeoutSec int               `json:"timeout_sec,omitempty"`
	Sync       bool              `json:"sync,omitempty"`
}

// MCPServerInstallResult reports the saved MCP server and optional tool sync outcome.
type MCPServerInstallResult struct {
	ID        uint64 `json:"id"`
	Name      string `json:"name"`
	Endpoint  string `json:"endpoint"`
	ToolCount int    `json:"tool_count"`
	SyncError string `json:"sync_error,omitempty"`
}

// Optional cross-module contracts implemented by aula-modules/ai and consumed by aula-modules/extensions.
var (
	SkillsListRequest      = RequestOf[struct{}, []SkillSummary]("aula.ai.skills.list")
	SkillsInstallRequest   = RequestOf[SkillInstallInput, SkillInstallResult]("aula.ai.skills.install")
	SkillsImportURLRequest = RequestOf[SkillURLImportInput, SkillInstallResult]("aula.ai.skills.import_url")
	MCPListRequest         = RequestOf[struct{}, []MCPServerSummary]("aula.ai.mcp.list")
	MCPInstallRequest      = RequestOf[MCPServerInstallInput, MCPServerInstallResult]("aula.ai.mcp.install")
)

// HasHandler reports whether any module has registered a listener for the given event or request name.
func (kit *Kit) HasHandler(name string) bool {
	if kit == nil || kit.events == nil || name == "" {
		return false
	}
	for _, info := range kit.Events().Info() {
		if info.Name == name {
			return true
		}
	}
	return false
}
