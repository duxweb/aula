package aula

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func pluginEnvEnabled(key string) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(key))) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

// PluginConfigFromEnv reads the standard module market and verification keys.
// Relative AULA_PLUGIN_KEYS paths resolve from root. The default file is optional.
// Applications with custom trust policies can supply PluginConfig directly.
func PluginConfigFromEnv(root string) (PluginConfig, error) {
	config := PluginConfig{Market: strings.TrimSpace(os.Getenv("AULA_MODULE_MARKET")), TrustedKeys: map[string]ed25519.PublicKey{}}
	keys := strings.TrimSpace(os.Getenv("AULA_PLUGIN_KEYS"))
	explicit := keys != ""
	if keys == "" {
		keys = filepath.Join(root, "config", "plugin-keys.json")
	} else if !filepath.IsAbs(keys) {
		keys = filepath.Join(root, keys)
	}
	data, err := os.ReadFile(keys)
	if err != nil && (explicit || !errors.Is(err, os.ErrNotExist)) {
		return config, err
	}
	if len(strings.TrimSpace(string(data))) > 0 {
		var values map[string]string
		if err := json.Unmarshal(data, &values); err != nil {
			return config, err
		}
		for rawID, rawValue := range values {
			id := strings.TrimSpace(rawID)
			if id == "" || id != rawID {
				return config, fmt.Errorf("invalid plugin public key id %q", rawID)
			}
			key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(rawValue))
			if err != nil || len(key) != ed25519.PublicKeySize {
				return config, fmt.Errorf("invalid plugin public key %q", id)
			}
			config.TrustedKeys[id] = ed25519.PublicKey(key)
		}
	}
	if pluginEnvEnabled("AULA_ALLOW_UNSIGNED_PLUGINS") {
		if !pluginEnvEnabled("AULA_DEV") {
			return config, errors.New("unsigned plugins require AULA_DEV=true")
		}
		config.AllowUnsigned = true
	}
	return config, nil
}
