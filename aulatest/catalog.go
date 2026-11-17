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
)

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
	return []string{"npx", "--yes", "@duxweb/lumi-check"}, true
}

func catalogIssues(t testing.TB, filesystem fs.FS) []Issue {
	t.Helper()
	command, available := catalogCommand()
	if !available {
		t.Log("Catalog checks skipped: Node.js is unavailable; static module and page checks still ran")
		return nil
	}
	var issues []Issue
	directory := t.TempDir()
	err := fs.WalkDir(filesystem, "pages", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || !strings.HasSuffix(name, ".json") {
			return err
		}
		data, err := fs.ReadFile(filesystem, name)
		if err != nil {
			return err
		}
		filename := filepath.Join(directory, filepath.Base(name))
		if err := os.WriteFile(filename, data, 0o600); err != nil {
			return err
		}
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		args := append(append([]string(nil), command[1:]...), filename, "--kind", "spec", "--json")
		output, err := exec.CommandContext(ctx, command[0], args...).CombinedOutput()
		cancel()
		if err != nil {
			var result struct {
				Issues []struct{ Path, Message string }
			}
			if json.Unmarshal(output, &result) == nil && len(result.Issues) > 0 {
				for _, issue := range result.Issues {
					issues = append(issues, Issue{Code: "catalog_validation", File: name, Path: issue.Path, Message: issue.Message})
				}
			} else {
				issues = append(issues, Issue{Code: "catalog_tool", File: name, Message: fmt.Sprintf("lumi-check: %v: %s", err, strings.TrimSpace(string(output)))})
			}
		}
		return nil
	})
	if err != nil {
		issues = append(issues, Issue{Code: "catalog_read", File: "pages", Message: err.Error()})
	}
	return issues
}
