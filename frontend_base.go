package aula

import (
	"fmt"
	"io/fs"
	"net/url"
	"path"
	"strings"
)

func (config *FrontendConfig) normalizeBase() error {
	if config.BaseURL == "" {
		config.BaseURL = "/admin/lumi"
	}
	parsed, err := url.Parse(config.BaseURL)
	if err != nil || parsed.Opaque != "" || parsed.User != nil || parsed.RawQuery != "" || parsed.ForceQuery || strings.Contains(config.BaseURL, "#") {
		return fmt.Errorf("aula: frontend BaseURL must be a root-relative path or an HTTP(S) URL without credentials, query, or fragment")
	}
	config.BaseURL = strings.TrimRight(config.BaseURL, "/")
	if parsed.IsAbs() {
		if (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Hostname() == "" {
			return fmt.Errorf("aula: external frontend BaseURL requires an absolute HTTP(S) URL")
		}
		if config.Base != nil {
			return fmt.Errorf("aula: frontend Base and an external BaseURL cannot be used together")
		}
		return nil
	}
	prefix := config.BaseURL
	if parsed.Host != "" || !strings.HasPrefix(prefix, "/") || prefix == "" || path.Clean(prefix) != prefix || strings.ContainsAny(prefix, "%{}\\ \t\r\n") {
		return fmt.Errorf("aula: local frontend BaseURL requires a clean root-relative path without wildcards or URL escapes")
	}
	for _, reserved := range []string{"/api/admin", "/admin/config.json", "/admin/manifest.json", "/admin/assets", "/admin/uploads", "/admin/i18n"} {
		if prefix == reserved || strings.HasPrefix(prefix, reserved+"/") || strings.HasPrefix(reserved, prefix+"/") {
			return fmt.Errorf("aula: frontend BaseURL %q overlaps the reserved path %s", prefix, reserved)
		}
	}
	if config.Base == nil {
		config.Base, err = fs.Sub(lumiBaseAssets, "base")
		if err != nil {
			return fmt.Errorf("aula: open embedded frontend base: %w", err)
		}
	}
	return nil
}

func (config FrontendConfig) validateBase() error {
	if config.Base == nil {
		return nil
	}
	for _, name := range []string{"lumi-admin.js", "lumi-admin.css"} {
		info, err := fs.Stat(config.Base, name)
		if err != nil {
			return fmt.Errorf("aula: frontend base requires %s at its filesystem root: %w", name, err)
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("aula: frontend base %s must be a regular file", name)
		}
	}
	return nil
}
