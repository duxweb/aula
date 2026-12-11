package aula

import (
	"context"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/duxweb/aula/assets"
	"github.com/duxweb/runa/command"
)

// I18nAuditOptions configures Kit.AuditI18n.
type I18nAuditOptions struct {
	Locale  string
	Module  string
	ScanDir string
	Strict  bool
}

// LocaleCoverage summarizes translation coverage for one locale across registered modules and host overrides.
type LocaleCoverage struct {
	Locale      string  `json:"locale"`
	Name        string  `json:"name"`
	Builtin     bool    `json:"builtin"`
	Enabled     bool    `json:"enabled"`
	Total       int     `json:"total"`
	Translated  int     `json:"translated"`
	Overridden  int     `json:"overridden"`
	Missing     int     `json:"missing"`
	Empty       int     `json:"empty"`
	CoveragePct float64 `json:"coverage_pct"`
}

// ModuleI18nAudit summarizes missing, orphan, and empty keys for one module.
type ModuleI18nAudit struct {
	Module          string              `json:"module"`
	BaseKeys        int                 `json:"base_keys"`
	MissingByLocale map[string][]string `json:"missing_by_locale,omitempty"`
	OrphanByLocale  map[string][]string `json:"orphan_by_locale,omitempty"`
	EmptyByLocale   map[string][]string `json:"empty_by_locale,omitempty"`
}

// CodeI18nIssue reports a static Go route i18n issue found in api/ or admin/ handlers.
type CodeI18nIssue struct {
	File   string `json:"file"`
	Line   int    `json:"line"`
	Kind   string `json:"kind"` // missing_key | raw_error_string | raw_err_error
	Call   string `json:"call"`
	Detail string `json:"detail"`
}

// I18nAuditReport is the structured result of Kit.AuditI18n and `i18n:audit`.
type I18nAuditReport struct {
	TotalModules        int               `json:"total_modules"`
	TotalKeys           int               `json:"total_keys"`
	HostOverridesLoaded bool              `json:"host_overrides_loaded"`
	Locales             []LocaleCoverage  `json:"locales"`
	Modules             []ModuleI18nAudit `json:"modules"`
	CodeIssues          []CodeI18nIssue   `json:"code_issues,omitempty"`
}

// AuditI18n audits locale coverage across all registered modules (merging host/System DB overrides
// when available) and optionally AST-scans Go api/ and admin/ handlers for uncovered errors.
func (kit *Kit) AuditI18n(ctx context.Context, opts I18nAuditOptions) (I18nAuditReport, error) {
	report := I18nAuditReport{}
	if kit == nil || kit.assets == nil {
		return report, nil
	}

	// Best-effort load of registered host/module runtime language overrides.
	if ok, err := kit.LoadLanguages(ctx); err == nil && ok {
		report.HostOverridesLoaded = true
	}

	allLocales := kit.assets.AllLocales()
	if !slices.Contains(allLocales, assets.FallbackLocale) {
		allLocales = append([]string{assets.FallbackLocale}, allLocales...)
	}
	targetLocales := allLocales
	if filterLoc := strings.TrimSpace(opts.Locale); filterLoc != "" {
		targetLocales = []string{filterLoc}
	}

	allModules := kit.assets.Modules()
	targetModules := allModules
	if filterMod := strings.TrimSpace(opts.Module); filterMod != "" {
		targetModules = nil
		for _, m := range allModules {
			if m == filterMod {
				targetModules = append(targetModules, m)
			}
		}
	}
	report.TotalModules = len(targetModules)

	// Build global canonical key set across target modules.
	globalBaseKeys := map[string]struct{}{}
	moduleAudits := make([]ModuleI18nAudit, 0, len(targetModules))
	scopedByLocale := make(map[string]map[string]string, len(targetLocales))

	// Preload host overrides per target locale.
	overridesByLocale := make(map[string]map[string]string, len(targetLocales))
	for _, loc := range targetLocales {
		overridesByLocale[loc] = kit.assets.OverrideKeys(loc)
		if strings.TrimSpace(opts.Module) != "" {
			scoped := make(map[string]string, len(overridesByLocale[loc]))
			for k, v := range overridesByLocale[loc] {
				if strings.TrimSpace(v) != "" {
					scoped[k] = v
				}
			}
			scopedByLocale[loc] = scoped
		}
	}

	for _, mod := range targetModules {
		files := kit.assets.ModuleLocaleFiles(mod)
		baseSet := map[string]struct{}{}
		for k := range files[assets.FallbackLocale] {
			baseSet[k] = struct{}{}
			globalBaseKeys[k] = struct{}{}
		}
		if strings.TrimSpace(opts.Module) != "" {
			for _, loc := range targetLocales {
				for k, v := range files[loc] {
					if _, hasOv := scopedByLocale[loc][k]; !hasOv {
						scopedByLocale[loc][k] = v
					}
				}
			}
		}
		// Include keys defined only in non-fallback locales in global union for orphan detection.
		ma := ModuleI18nAudit{
			Module:          mod,
			BaseKeys:        len(baseSet),
			MissingByLocale: map[string][]string{},
			OrphanByLocale:  map[string][]string{},
			EmptyByLocale:   map[string][]string{},
		}

		for _, loc := range targetLocales {
			table := files[loc]
			overrides := overridesByLocale[loc]

			var missing, orphan, empty []string
			for k := range baseSet {
				v, hasFile := table[k]
				ov, hasOv := overrides[k]
				if hasOv && strings.TrimSpace(ov) != "" {
					continue
				}
				if !hasFile {
					missing = append(missing, k)
				} else if strings.TrimSpace(v) == "" {
					empty = append(empty, k)
				}
			}
			if loc != assets.FallbackLocale {
				for k := range table {
					if _, inBase := baseSet[k]; !inBase {
						orphan = append(orphan, k)
					}
				}
			}
			slices.Sort(missing)
			slices.Sort(orphan)
			slices.Sort(empty)
			if len(missing) > 0 {
				ma.MissingByLocale[loc] = missing
			}
			if len(orphan) > 0 {
				ma.OrphanByLocale[loc] = orphan
			}
			if len(empty) > 0 {
				ma.EmptyByLocale[loc] = empty
			}
		}
		if len(ma.MissingByLocale) == 0 {
			ma.MissingByLocale = nil
		}
		if len(ma.OrphanByLocale) == 0 {
			ma.OrphanByLocale = nil
		}
		if len(ma.EmptyByLocale) == 0 {
			ma.EmptyByLocale = nil
		}
		moduleAudits = append(moduleAudits, ma)
	}
	report.TotalKeys = len(globalBaseKeys)
	report.Modules = moduleAudits

	// Compute per-locale coverage summaries.
	coverages := make([]LocaleCoverage, 0, len(targetLocales))
	for _, loc := range targetLocales {
		var merged map[string]string
		if strings.TrimSpace(opts.Module) != "" {
			merged = scopedByLocale[loc]
		} else {
			merged, _ = kit.assets.Messages(loc)
		}
		overrides := overridesByLocale[loc]
		translated, overridden, missing, empty := 0, 0, 0, 0
		for k := range globalBaseKeys {
			if ov, ok := overrides[k]; ok && strings.TrimSpace(ov) != "" {
				overridden++
			}
			v, exists := merged[k]
			if !exists {
				missing++
			} else if strings.TrimSpace(v) == "" {
				empty++
			} else {
				translated++
			}
		}
		var pct float64
		if len(globalBaseKeys) > 0 {
			pct = math.Round(float64(translated)/float64(len(globalBaseKeys))*1000) / 10
		} else {
			pct = 100
		}
		coverages = append(coverages, LocaleCoverage{
			Locale:      loc,
			Name:        kit.LocaleLabel(loc),
			Builtin:     kit.assets.BuiltinLocale(loc),
			Enabled:     kit.assets.LocaleEnabled(loc),
			Total:       len(globalBaseKeys),
			Translated:  translated,
			Overridden:  overridden,
			Missing:     missing,
			Empty:       empty,
			CoveragePct: pct,
		})
	}
	report.Locales = coverages

	// Optional Go AST scan for uncovered ctx.Error(...) / ctx.T(...) calls in api/ and admin/.
	if scanDir := strings.TrimSpace(opts.ScanDir); scanDir != "" {
		baseCatalog, _ := kit.assets.Messages(assets.FallbackLocale)
		issues, err := scanGoI18nIssues(scanDir, strings.TrimSpace(opts.Module), baseCatalog)
		if err != nil {
			return report, err
		}
		report.CodeIssues = issues
	}

	return report, nil
}

func scanGoI18nIssues(root, moduleFilter string, baseCatalog map[string]string) ([]CodeI18nIssue, error) {
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		return nil, nil
	}
	fset := token.NewFileSet()
	var issues []CodeI18nIssue

	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if d.IsDir() {
			name := d.Name()
			if name == ".git" || name == "vendor" || name == "node_modules" || name == "storage" || name == "public" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(d.Name(), ".go") || strings.HasSuffix(d.Name(), "_test.go") {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			rel = p
		}
		slash := filepath.ToSlash(rel)
		// Only inspect HTTP handler packages (api/ and admin/).
		if !strings.Contains(slash, "/api/") && !strings.Contains(slash, "/admin/") && !strings.HasPrefix(slash, "api/") && !strings.HasPrefix(slash, "admin/") {
			return nil
		}
		if moduleFilter != "" && !strings.Contains(slash, "/"+moduleFilter+"/") && !strings.HasPrefix(slash, moduleFilter+"/") {
			return nil
		}
		file, err := parser.ParseFile(fset, p, nil, 0)
		if err != nil {
			return nil
		}
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || isNonRouteReceiver(sel.X) {
				return true
			}
			method := sel.Sel.Name
			var arg ast.Expr
			if method == "Error" && len(call.Args) >= 2 && isHTTPStatusArg(call.Args[0]) {
				arg = call.Args[1]
			} else if method == "T" && len(call.Args) >= 1 {
				arg = call.Args[0]
			} else {
				return true
			}
			pos := fset.Position(call.Pos())
			switch expr := arg.(type) {
			case *ast.BasicLit:
				if expr.Kind != token.STRING {
					return true
				}
				val, err := strconv.Unquote(expr.Value)
				if err != nil || strings.TrimSpace(val) == "" {
					return true
				}
				if looksLikeI18nKey(val) {
					if _, exists := baseCatalog[val]; !exists {
						issues = append(issues, CodeI18nIssue{
							File:   slash,
							Line:   pos.Line,
							Kind:   "missing_key",
							Call:   "ctx." + method,
							Detail: val,
						})
					}
				} else if method == "Error" {
					issues = append(issues, CodeI18nIssue{
						File:   slash,
						Line:   pos.Line,
						Kind:   "raw_error_string",
						Call:   "ctx.Error",
						Detail: val,
					})
				}
			case *ast.CallExpr:
				if method == "Error" {
					if innerSel, ok := expr.Fun.(*ast.SelectorExpr); ok && innerSel.Sel.Name == "Error" && len(expr.Args) == 0 {
						issues = append(issues, CodeI18nIssue{
							File:   slash,
							Line:   pos.Line,
							Kind:   "raw_err_error",
							Call:   "ctx.Error",
							Detail: "err.Error()",
						})
					}
				}
			}
			return true
		})
		return nil
	})
	return issues, err
}

func isNonRouteReceiver(expr ast.Expr) bool {
	ident, ok := expr.(*ast.Ident)
	if !ok {
		return false
	}
	switch strings.ToLower(ident.Name) {
	case "log", "logger", "slog", "zap", "zerolog", "fmt", "errors", "t", "b", "tb":
		return true
	default:
		return false
	}
}

func isHTTPStatusArg(expr ast.Expr) bool {
	switch e := expr.(type) {
	case *ast.BasicLit:
		if e.Kind != token.INT {
			return false
		}
		n, err := strconv.Atoi(e.Value)
		return err == nil && n >= 100 && n <= 599
	case *ast.SelectorExpr:
		if pkg, ok := e.X.(*ast.Ident); ok && pkg.Name == "http" && strings.HasPrefix(e.Sel.Name, "Status") {
			return true
		}
		return strings.HasPrefix(e.Sel.Name, "Status")
	case *ast.Ident:
		lower := strings.ToLower(e.Name)
		return strings.Contains(lower, "status") || strings.Contains(lower, "code")
	default:
		return false
	}
}

func looksLikeI18nKey(s string) bool {
	if s == "" || strings.ContainsAny(s, " \t\n\r:/") || !strings.Contains(s, ".") {
		return false
	}
	parts := strings.Split(s, ".")
	if len(parts) < 2 {
		return false
	}
	for _, part := range parts {
		if part == "" {
			return false
		}
		for _, r := range part {
			if !((r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' || r == '-') {
				return false
			}
		}
	}
	return true
}

type i18nAuditCommand struct{ kit *Kit }

func (i18nAuditCommand) Name() string { return "i18n:audit" }
func (i18nAuditCommand) Summary() string {
	return "Audit i18n locale coverage, missing keys, and uncovered Go error strings"
}

func (i18nAuditCommand) Flags(flags *command.FlagSet) {
	flags.String("locale", "", "Filter audit to one locale (e.g. zh-CN)")
	flags.String("module", "", "Filter audit to one module (e.g. member)")
	flags.String("scan", ".", "Go source directory to scan api/ and admin/ handlers (empty to skip)")
	flags.Bool("json", false, "Output structured JSON report")
	flags.Bool("strict", false, "Exit non-zero if missing keys or uncovered Go error strings are found")
}

func (cmd i18nAuditCommand) Run(ctx context.Context, output *command.Context) error {
	opts := I18nAuditOptions{
		Locale:  output.Get[string]("locale"),
		Module:  output.Get[string]("module"),
		ScanDir: output.Get[string]("scan", "."),
		Strict:  output.Get[bool]("strict"),
	}
	report, err := cmd.kit.AuditI18n(ctx, opts)
	if err != nil {
		return err
	}
	if output.Get[bool]("json") {
		if err := output.JSON(report); err != nil {
			return err
		}
	} else {
		_ = output.Println(fmt.Sprintf("i18n audit: %d modules, %d canonical keys (host overrides loaded: %v)", report.TotalModules, report.TotalKeys, report.HostOverridesLoaded))
		_ = output.Table(report.Locales)
		for _, m := range report.Modules {
			for loc, keys := range m.MissingByLocale {
				_ = output.Println(fmt.Sprintf("  [missing] module=%s locale=%s count=%d keys=%s", m.Module, loc, len(keys), strings.Join(keys, ", ")))
			}
			for loc, keys := range m.OrphanByLocale {
				_ = output.Println(fmt.Sprintf("  [orphan]  module=%s locale=%s count=%d keys=%s", m.Module, loc, len(keys), strings.Join(keys, ", ")))
			}
			for loc, keys := range m.EmptyByLocale {
				_ = output.Println(fmt.Sprintf("  [empty]   module=%s locale=%s count=%d keys=%s", m.Module, loc, len(keys), strings.Join(keys, ", ")))
			}
		}
		if len(report.CodeIssues) > 0 {
			_ = output.Println(fmt.Sprintf("\nGo handler i18n issues (%d):", len(report.CodeIssues)))
			for _, iss := range report.CodeIssues {
				_ = output.Println(fmt.Sprintf("  [%s] %s:%d %s -> %s", iss.Kind, iss.File, iss.Line, iss.Call, iss.Detail))
			}
		}
	}

	if opts.Strict {
		missingTotal := 0
		for _, loc := range report.Locales {
			if loc.Enabled {
				missingTotal += loc.Missing + loc.Empty
			}
		}
		if missingTotal > 0 || len(report.CodeIssues) > 0 {
			return fmt.Errorf("i18n:audit failed: %d missing/empty translations, %d Go code issues", missingTotal, len(report.CodeIssues))
		}
	}
	return nil
}
