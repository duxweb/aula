package aulatest

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/duxweb/aula/assets"
)

const catalogPackage = "@duxweb/lumi-check@0.1.10"

// The explicit command supports CI, installed tools and a neighboring Lumi
// checkout. It never requires Node or lumi-check in the deployed Go binary.
func catalogCommand() ([]string, bool) {
	node, err := exec.LookPath("node")
	if err != nil {
		return nil, false
	}
	if command := os.Getenv("AULA_LUMI_CHECK"); command != "" {
		if strings.HasSuffix(command, ".js") || strings.HasSuffix(command, ".mjs") {
			return []string{node, command}, true
		}
		return []string{command}, true
	}
	if command, err := exec.LookPath("lumi-check"); err == nil {
		return []string{command}, true
	}
	current, _ := os.Getwd()
	for root := current; ; root = filepath.Dir(root) {
		for _, relative := range []string{"node_modules/@duxweb/lumi-check/dist/cli.js", "dux-js/packages/check/dist/cli.js"} {
			candidate := filepath.Join(root, relative)
			if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
				return []string{node, candidate}, true
			}
		}
		if filepath.Dir(root) == root {
			break
		}
	}
	return []string{"npx", "--yes", catalogPackage}, true
}

func runCatalogCheck(command []string, directory, name string, data []byte, catalogPath string) []Issue {
	safeName := strings.ReplaceAll(name, "/", "__")
	filename := filepath.Join(directory, safeName)
	if err := os.WriteFile(filename, data, 0o600); err != nil {
		return []Issue{{Code: "catalog_write", File: name, Message: err.Error()}}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	args := append(append([]string(nil), command[1:]...), filename, "--kind", "spec", "--json")
	if trimmed := strings.TrimSpace(catalogPath); trimmed != "" {
		args = append(args, "--catalog", trimmed)
	}
	output, err := exec.CommandContext(ctx, command[0], args...).CombinedOutput()
	cancel()
	if err == nil {
		return nil
	}
	var result struct {
		Issues []struct{ Path, Message string }
	}
	if json.Unmarshal(output, &result) == nil && len(result.Issues) > 0 {
		issues := make([]Issue, 0, len(result.Issues))
		for _, issue := range result.Issues {
			issues = append(issues, Issue{Code: "catalog_validation", File: name, Path: issue.Path, Message: issue.Message})
		}
		return issues
	}
	return []Issue{{Code: "catalog_tool", File: name, Message: fmt.Sprintf("lumi-check: %v: %s", err, strings.TrimSpace(string(output)))}}
}

func catalogIssues(t testing.TB, filesystem fs.FS, catalogPaths ...string) []Issue {
	t.Helper()
	command, available := catalogCommand()
	if !available {
		t.Log("Catalog checks skipped: Node.js is unavailable; static module and page checks still ran")
		return nil
	}
	catalogPath := ""
	if len(catalogPaths) > 0 {
		catalogPath = strings.TrimSpace(catalogPaths[0])
	}
	var issues []Issue
	directory := t.TempDir()
	err := fs.WalkDir(filesystem, "pages", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !strings.HasSuffix(name, ".json") {
			return err
		}
		data, err := assets.ReadPage(filesystem, name)
		if err != nil {
			return err
		}
		issues = append(issues, runCatalogCheck(command, directory, name, data, catalogPath)...)
		return nil
	})
	if err != nil {
		issues = append(issues, Issue{Code: "catalog_read", File: "pages", Message: err.Error()})
	}
	// Also validate settings/*.json fragments wrapped as the Stack Spec they become at runtime.
	if entries, err := fs.ReadDir(filesystem, "settings"); err == nil {
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
				continue
			}
			name := "settings/" + entry.Name()
			raw, err := fs.ReadFile(filesystem, name)
			if err != nil {
				issues = append(issues, Issue{Code: "catalog_read", File: name, Message: err.Error()})
				continue
			}
			var fragment struct {
				State    map[string]any `json:"state"`
				Elements map[string]any `json:"elements"`
				Children []any          `json:"children"`
			}
			if err := json.Unmarshal(raw, &fragment); err != nil {
				continue // malformed JSON is already reported by InspectPages
			}
			elements := map[string]any{"section": map[string]any{"type": "Stack", "props": map[string]any{}, "children": fragment.Children}}
			for id, element := range fragment.Elements {
				elements[id] = element
			}
			wrapped, err := json.Marshal(map[string]any{"root": "section", "state": fragment.State, "elements": elements})
			if err != nil {
				continue
			}
			issues = append(issues, runCatalogCheck(command, directory, name, wrapped, catalogPath)...)
		}
	}
	return issues
}
