package aula

import (
	"bytes"
	"encoding/json"
	"strings"
	"unicode"
)

// RedactedSentinel is the marker substituted for sensitive values (API keys,
// secrets, tokens, passwords) when returning admin API payloads to AI agents
// or persisting AI tool audit arguments.
const RedactedSentinel = "[REDACTED]"

// nonSensitiveFieldAllowlist exempts public metadata/identifier fields that end in "_key"
// or contain "secret"/"token" terminology.
var nonSensitiveFieldAllowlist = map[string]bool{
	"app_key":         true,
	"public_key":      true,
	"label_key":       true,
	"title_key":       true,
	"description_key": true,
	"idempotency_key": true,
	"primary_key":     true,
	"sort_key":        true,
	"cache_key":       true,
	"group_key":       true,
	"provider_key":    true,
	"model_key":       true,
	"asset_key":       true,
	"secret_id":       true,
}

// sensitiveWordTokens follows Sentry DEFAULT_SCRUBBED_FIELDS + Gitleaks generic credential
// keywords: matching whole word segments (singular "token" naturally excludes "prompt_tokens"
// / "total_tokens") removes the need to enumerate every vendor-specific field name.
var sensitiveWordTokens = map[string]bool{
	"password":      true,
	"passwd":        true,
	"secret":        true,
	"token":         true,
	"authorization": true,
	"cookie":        true,
	"credential":    true,
	"credentials":   true,
	"apikey":        true,
}

func normalizeFieldName(key string) string {
	key = strings.TrimSpace(key)
	if key == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(key) + 4)
	runes := []rune(key)
	for i, r := range runes {
		if r == '-' || r == ' ' || r == '.' {
			b.WriteByte('_')
			continue
		}
		if unicode.IsUpper(r) {
			if i > 0 && runes[i-1] != '_' && runes[i-1] != '-' && (unicode.IsLower(runes[i-1]) || (i+1 < len(runes) && unicode.IsLower(runes[i+1]))) {
				b.WriteByte('_')
			}
			b.WriteRune(unicode.ToLower(r))
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func splitFieldTokens(nk string) []string {
	raw := strings.Split(nk, "_")
	out := make([]string, 0, len(raw))
	for _, part := range raw {
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

func isConfigContainerKey(key string) bool {
	switch normalizeFieldName(key) {
	case "config", "config_raw", "headers", "credentials", "auth", "extra", "meta":
		return true
	}
	return false
}

func isSensitiveField(key string, inConfigObj bool) bool {
	nk := normalizeFieldName(key)
	if nk == "" || nonSensitiveFieldAllowlist[nk] {
		return false
	}
	if strings.HasPrefix(nk, "has_") || strings.HasSuffix(nk, "_prefix") {
		return false
	}
	tokens := splitFieldTokens(nk)
	if len(tokens) == 0 {
		return false
	}
	for _, tok := range tokens {
		if sensitiveWordTokens[tok] {
			return true
		}
	}
	if tokens[len(tokens)-1] == "key" {
		return len(tokens) >= 2 || inConfigObj
	}
	return false
}

func looksLikeSecretValue(s string) bool {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" || trimmed == RedactedSentinel {
		return false
	}
	if strings.HasPrefix(trimmed, "sk-") && len(trimmed) >= 20 {
		return true
	}
	if strings.HasPrefix(trimmed, "re_") && len(trimmed) >= 20 {
		return true
	}
	if (strings.HasPrefix(trimmed, "ghp_") || strings.HasPrefix(trimmed, "gho_") || strings.HasPrefix(trimmed, "ghs_")) && len(trimmed) >= 20 {
		return true
	}
	if strings.HasPrefix(trimmed, "AKIA") && len(trimmed) >= 16 {
		return true
	}
	if strings.Contains(trimmed, "-----BEGIN ") && strings.Contains(trimmed, "PRIVATE KEY-----") {
		return true
	}
	if strings.HasPrefix(trimmed, "Bearer ") && len(strings.TrimSpace(trimmed[len("Bearer "):])) >= 12 {
		return true
	}
	return false
}

// RedactSensitiveJSON recursively replaces sensitive credential values inside a
// JSON payload (including nested JSON strings such as config_raw) with RedactedSentinel.
// Non-JSON inputs are returned unchanged.
func RedactSensitiveJSON(raw []byte) []byte {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || !json.Valid(trimmed) {
		return raw
	}
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.UseNumber()
	var parsed any
	if err := dec.Decode(&parsed); err != nil {
		return raw
	}
	redacted := redactValue(parsed, false)
	out, err := json.Marshal(redacted)
	if err != nil {
		return raw
	}
	return out
}

func redactValue(v any, inConfigObj bool) any {
	switch val := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(val))
		for k, item := range val {
			if str, ok := item.(string); ok {
				if isSensitiveField(k, inConfigObj) {
					if strings.TrimSpace(str) != "" {
						out[k] = RedactedSentinel
					} else {
						out[k] = str
					}
					continue
				}
				trimmed := strings.TrimSpace(str)
				if isConfigContainerKey(k) && strings.HasPrefix(trimmed, "{") && strings.HasSuffix(trimmed, "}") && json.Valid([]byte(trimmed)) {
					dec := json.NewDecoder(strings.NewReader(trimmed))
					dec.UseNumber()
					var nested any
					if err := dec.Decode(&nested); err == nil {
						if enc, err := json.Marshal(redactValue(nested, true)); err == nil {
							out[k] = string(enc)
							continue
						}
					}
				}
				if looksLikeSecretValue(str) {
					out[k] = RedactedSentinel
					continue
				}
				out[k] = str
				continue
			}
			out[k] = redactValue(item, inConfigObj || isConfigContainerKey(k))
		}
		return out
	case []any:
		out := make([]any, len(val))
		for i, item := range val {
			out[i] = redactValue(item, inConfigObj)
		}
		return out
	case string:
		if looksLikeSecretValue(val) {
			return RedactedSentinel
		}
		return val
	default:
		return v
	}
}

// StripRedactedSentinel removes regular object fields whose value equals RedactedSentinel
// before an AI write request is dispatched, preventing redacted placeholders from
// overwriting stored credentials. Entries inside config/config_raw containers keep
// RedactedSentinel intact so channel update handlers can restore those keys via
// MergePreservingRedactedConfig.
func StripRedactedSentinel(body any) any {
	if body == nil {
		return nil
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return body
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var parsed any
	if err := dec.Decode(&parsed); err != nil {
		return body
	}
	return stripSentinelValue(parsed, false)
}

func stripSentinelValue(v any, inConfigObj bool) any {
	switch val := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(val))
		for k, item := range val {
			if str, ok := item.(string); ok && strings.TrimSpace(str) == RedactedSentinel {
				if inConfigObj {
					out[k] = RedactedSentinel
				}
				continue
			}
			out[k] = stripSentinelValue(item, inConfigObj || isConfigContainerKey(k))
		}
		return out
	case []any:
		out := make([]any, len(val))
		for i, item := range val {
			out[i] = stripSentinelValue(item, inConfigObj)
		}
		return out
	default:
		return v
	}
}

// MergePreservingRedactedConfig merges incomingJSON over existingJSON so that any key
// set to RedactedSentinel in incomingJSON preserves its previous value from existingJSON.
func MergePreservingRedactedConfig(existingJSON, incomingJSON string) (string, error) {
	incoming := map[string]any{}
	if strings.TrimSpace(incomingJSON) != "" {
		dec := json.NewDecoder(strings.NewReader(incomingJSON))
		dec.UseNumber()
		if err := dec.Decode(&incoming); err != nil {
			return "", err
		}
	}
	existing := map[string]any{}
	if strings.TrimSpace(existingJSON) != "" {
		dec := json.NewDecoder(strings.NewReader(existingJSON))
		dec.UseNumber()
		_ = dec.Decode(&existing)
	}
	merged := mergeRedactedMaps(existing, incoming)
	b, err := json.Marshal(merged)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func mergeRedactedMaps(existing, incoming map[string]any) map[string]any {
	out := make(map[string]any, len(incoming))
	for k, v := range incoming {
		if str, ok := v.(string); ok && strings.TrimSpace(str) == RedactedSentinel {
			if prev, hasPrev := existing[k]; hasPrev {
				out[k] = prev
			}
			continue
		}
		if subIn, ok := v.(map[string]any); ok {
			if subEx, okEx := existing[k].(map[string]any); okEx {
				out[k] = mergeRedactedMaps(subEx, subIn)
				continue
			}
		}
		out[k] = v
	}
	return out
}
