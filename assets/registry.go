package assets

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"slices"
	"strings"
	"sync"

	"golang.org/x/text/language"
)

// FallbackLocale is the language every key is written in. Other locales fall
// back to it, so it can be neither disabled nor removed.
const FallbackLocale = "en-US"

// Languages is what a host changed about the languages modules ship: texts
// that replace module text, languages that exist without any module file,
// languages that are switched off, and the names languages are shown under.
// The registry only layers it over the module files; where it is stored is
// the host's business.
type Languages struct {
	// Overrides holds replacement texts as locale → key → text. An override
	// wins over the module's text; an empty one is ignored.
	Overrides map[string]map[string]string
	// Added lists locales that exist without a module file. A locale with
	// overrides is listed whether or not it is named here.
	Added []string
	// Disabled lists locales that are kept but not offered. The fallback
	// locale is never disabled.
	Disabled []string
	// Names holds display names by locale.
	Names map[string]string
}

// languages is a validated private copy of Languages.
type languages struct {
	overrides map[string]map[string]string
	added     map[string]bool
	disabled  map[string]bool
	names     map[string]string
}

const (
	// maxMatchCacheEntries caps the per-generation Accept-Language lookup cache
	// so adversarial/random headers can never cause unbounded memory growth.
	maxMatchCacheEntries = 256
	maxMatchCacheKeyLen  = 128
)

type matchCacheEntry struct {
	locale string
	ok     bool
}

// Registry stores read-only module asset filesystems.
type Registry struct {
	mu      sync.RWMutex
	modules map[string]fs.FS
	// locales, base and merged cache what the module files say: the locales
	// they define, each locale's module text, and that text with the
	// overrides applied. A module being registered or removed drops all
	// three; new overrides drop merged only.
	locales       []string
	base          map[string]map[string]string
	merged        map[string]*localeTable
	languages     languages
	augmentLocale func(locale string, texts map[string]string)
	generation    uint64
	matcherGen    uint64
	matcherNames  []string
	matcherSet    map[string]struct{}
	matcher       language.Matcher
	matchCacheGen uint64
	matchCache    map[string]matchCacheEntry
}

// NewRegistry creates an empty asset registry.
func NewRegistry() *Registry { return &Registry{modules: make(map[string]fs.FS)} }

// invalidate drops everything derived from module files. The caller holds
// the write lock.
func (registry *Registry) invalidate() {
	registry.locales, registry.base, registry.merged = nil, nil, nil
	registry.generation++
}

// Unregister removes a module's assets after its process has been stopped.
func (registry *Registry) Unregister(module string) {
	registry.mu.Lock()
	defer registry.mu.Unlock()
	delete(registry.modules, module)
	registry.invalidate()
}

// Register associates a module name with its embedded or development filesystem.
func (registry *Registry) Register(module string, filesystem fs.FS) error {
	if !validModule(module) {
		return fmt.Errorf("assets: invalid module name %q", module)
	}
	if filesystem == nil {
		return fmt.Errorf("assets: filesystem is required")
	}
	registry.mu.Lock()
	defer registry.mu.Unlock()
	if _, exists := registry.modules[module]; exists {
		return fmt.Errorf("assets: module %q is already registered", module)
	}
	registry.modules[module] = filesystem
	registry.invalidate()
	return nil
}

// SetLanguages replaces the previous languages as a whole. Texts served
// afterwards reflect it; invalid locale names and empty texts are dropped.
func (registry *Registry) SetLanguages(input Languages) {
	next := languages{overrides: map[string]map[string]string{}, added: map[string]bool{}, disabled: map[string]bool{}, names: map[string]string{}}
	for locale, texts := range input.Overrides {
		if !validLocale(locale) {
			continue
		}
		kept := make(map[string]string, len(texts))
		for key, text := range texts {
			if key != "" && text != "" {
				kept[key] = text
			}
		}
		if len(kept) > 0 {
			next.overrides[locale] = kept
		}
	}
	for _, locale := range input.Added {
		if validLocale(locale) {
			next.added[locale] = true
		}
	}
	for _, locale := range input.Disabled {
		if validLocale(locale) && locale != FallbackLocale {
			next.disabled[locale] = true
		}
	}
	for locale, name := range input.Names {
		if name = strings.TrimSpace(name); name != "" && validLocale(locale) {
			next.names[locale] = name
		}
	}
	registry.mu.Lock()
	defer registry.mu.Unlock()
	registry.languages = next
	registry.merged = nil
	registry.generation++
}

// Open returns a module asset after validating its relative path.
func (registry *Registry) Open(module, name string) (fs.File, error) {
	if !validModule(module) || name == "." || !fs.ValidPath(name) {
		return nil, fs.ErrInvalid
	}
	filesystem, err := registry.FS(module)
	if err != nil {
		return nil, err
	}
	if strings.HasPrefix(name, "pages/") && strings.HasSuffix(name, ".json") {
		data, err := ReadPage(filesystem, name)
		if err != nil {
			return nil, err
		}
		return Snapshot{name: data}.Open(name)
	}
	return filesystem.Open(name)
}

// Modules returns the registered module names in stable order.
func (registry *Registry) Modules() []string {
	registry.mu.RLock()
	defer registry.mu.RUnlock()
	modules := slices.AppendSeq(make([]string, 0, len(registry.modules)), maps.Keys(registry.modules))
	slices.Sort(modules)
	return modules
}

// Locales returns the locales on offer: those of registered modules and
// those added by the host, without the disabled ones.
func (registry *Registry) Locales() []string {
	return registry.localesFor(false)
}

// AllLocales returns every known locale in name order, disabled ones included.
func (registry *Registry) AllLocales() []string { return registry.localesFor(true) }

func (registry *Registry) localesFor(includeDisabled bool) []string {
	result := slices.Clone(registry.moduleLocales())
	registry.mu.RLock()
	defer registry.mu.RUnlock()
	result = slices.AppendSeq(result, maps.Keys(registry.languages.added))
	result = slices.AppendSeq(result, maps.Keys(registry.languages.overrides))
	if !includeDisabled {
		result = slices.DeleteFunc(result, func(locale string) bool { return registry.languages.disabled[locale] })
	}
	slices.Sort(result)
	return slices.Compact(result)
}

// BuiltinLocale reports whether a module ships a file for locale.
func (registry *Registry) BuiltinLocale(locale string) bool {
	_, ok := slices.BinarySearch(registry.moduleLocales(), locale)
	return ok
}

// LocaleEnabled reports whether a known locale is on offer.
func (registry *Registry) LocaleEnabled(locale string) bool {
	builtin := registry.BuiltinLocale(locale)
	registry.mu.RLock()
	defer registry.mu.RUnlock()
	return !registry.languages.disabled[locale] && (builtin || registry.languages.added[locale] || len(registry.languages.overrides[locale]) != 0)
}

// LocaleName returns the display name set for a locale, or "" when the host
// set none.
func (registry *Registry) LocaleName(locale string) string {
	registry.mu.RLock()
	defer registry.mu.RUnlock()
	return registry.languages.names[locale]
}

// moduleLocales returns the locales module files define, in name order. The
// result is shared and must not be changed.
func (registry *Registry) moduleLocales() []string {
	// Development assets are read from disk and may change between requests.
	cacheable := os.Getenv("AULA_DEV") != "true"
	registry.mu.RLock()
	cached, generation := registry.locales, registry.generation
	registry.mu.RUnlock()
	if cached != nil && cacheable {
		return cached
	}
	locales := make(map[string]struct{})
	for _, module := range registry.Modules() {
		filesystem, err := registry.FS(module)
		if err != nil {
			continue
		}
		entries, err := fs.ReadDir(filesystem, "locales")
		if err != nil {
			continue
		}
		for _, entry := range entries {
			name := entry.Name()
			if entry.IsDir() || !strings.HasSuffix(name, ".json") {
				continue
			}
			locale := strings.TrimSuffix(name, ".json")
			if validLocale(locale) {
				locales[locale] = struct{}{}
			}
		}
	}
	result := slices.Sorted(maps.Keys(locales))
	if result == nil {
		result = []string{}
	}
	if cacheable {
		registry.mu.Lock()
		if registry.generation == generation {
			registry.locales = result
		}
		registry.mu.Unlock()
	}
	return result
}

// FS returns one module's read-only asset filesystem.
func (registry *Registry) FS(module string) (fs.FS, error) {
	registry.mu.RLock()
	filesystem, exists := registry.modules[module]
	registry.mu.RUnlock()
	if !exists {
		return nil, fs.ErrNotExist
	}
	return filesystem, nil
}

// Messages returns a locale's texts: the namespaced module translations
// merged into one table, with the overrides applied. A locale that exists
// only as overrides holds nothing else; filling its gaps from the fallback
// locale is left to the reader. The caller owns the returned map.
func (registry *Registry) Messages(locale string) (map[string]string, error) {
	messages, err := registry.messagesFor(locale)
	if err != nil {
		return nil, err
	}
	return maps.Clone(messages.texts), nil
}

// ModuleMessages returns a locale's texts as the module files define them,
// before any override. The caller owns the returned map.
func (registry *Registry) ModuleMessages(locale string) (map[string]string, error) {
	messages, err := registry.moduleMessagesFor(locale)
	if err != nil {
		return nil, err
	}
	return maps.Clone(messages), nil
}

// Translate looks one key up in a locale's texts, overrides included.
func (registry *Registry) Translate(locale, key string) (string, bool) {
	if key == "" {
		return "", false
	}
	messages, err := registry.messagesFor(locale)
	if err != nil {
		return "", false
	}
	text, ok := messages.texts[key]
	return text, ok && text != ""
}

// ModuleText looks one key up in a locale's module files, ignoring overrides.
func (registry *Registry) ModuleText(locale, key string) (string, bool) {
	if key == "" {
		return "", false
	}
	messages, err := registry.moduleMessagesFor(locale)
	if err != nil {
		return "", false
	}
	text, ok := messages[key]
	return text, ok && text != ""
}

type localeTable struct {
	texts map[string]string
	once  sync.Once
	body  []byte
	tag   string
}

// SetLocaleAugmenter installs an optional callback that appends synthesized
// keys (such as tool display labels) to each merged locale map before it is
// cached and ETag-hashed.
func (registry *Registry) SetLocaleAugmenter(fn func(locale string, texts map[string]string)) {
	registry.mu.Lock()
	defer registry.mu.Unlock()
	registry.augmentLocale = fn
	registry.merged = nil
	registry.generation++
}

// InvalidateLocales drops cached merged locale tables so the next read rebuilds
// them with fresh augmenter output and a new ETag.
func (registry *Registry) InvalidateLocales() {
	registry.mu.Lock()
	defer registry.mu.Unlock()
	registry.merged = nil
	registry.generation++
}

// LocaleDocument opens an independent reader over the encoded JSON and returns its strong ETag.
func (registry *Registry) LocaleDocument(locale string) (*bytes.Reader, string, error) {
	table, err := registry.messagesFor(locale)
	if err != nil {
		return nil, "", err
	}
	registry.mu.RLock()
	augment := registry.augmentLocale
	registry.mu.RUnlock()
	table.once.Do(func() {
		texts := table.texts
		if augment != nil {
			texts = maps.Clone(texts)
			augment(locale, texts)
		}
		data, _ := json.Marshal(texts) // A map[string]string is always JSON encodable.
		sum := sha256.Sum256(data)
		table.body, table.tag = data, `"`+hex.EncodeToString(sum[:16])+`"`
	})
	return bytes.NewReader(table.body), table.tag, nil
}

// isKnownLocale reports whether locale is the fallback, shipped by a module,
// or configured by host languages (added or overridden). Unknown locales must
// never be inserted into base/merged caches to prevent unbounded memory growth.
func (registry *Registry) isKnownLocale(locale string) bool {
	if locale == FallbackLocale || registry.BuiltinLocale(locale) {
		return true
	}
	registry.mu.RLock()
	known := registry.languages.added[locale] || len(registry.languages.overrides[locale]) != 0
	registry.mu.RUnlock()
	return known
}

// messagesFor returns the shared, read-only table for a locale with the
// overrides applied.
func (registry *Registry) messagesFor(locale string) (*localeTable, error) {
	if !validLocale(locale) {
		return nil, fmt.Errorf("assets: invalid locale %q", locale)
	}
	cacheable := os.Getenv("AULA_DEV") != "true"
	registry.mu.RLock()
	cached, overrides, generation := registry.merged[locale], registry.languages.overrides[locale], registry.generation
	registry.mu.RUnlock()
	if cached != nil && cacheable {
		return cached, nil
	}
	result, err := registry.moduleMessagesFor(locale)
	if err != nil {
		return nil, err
	}
	// Without overrides the module table is served as it is.
	if len(overrides) > 0 {
		result = maps.Clone(result)
		maps.Copy(result, overrides)
	}
	table := &localeTable{texts: result}
	if cacheable && (len(result) > 0 || registry.isKnownLocale(locale)) {
		registry.mu.Lock()
		// Modules or overrides that changed meanwhile make this table stale.
		if registry.generation == generation {
			if registry.merged == nil {
				registry.merged = map[string]*localeTable{}
			}
			if existing := registry.merged[locale]; existing != nil {
				table = existing
			} else {
				registry.merged[locale] = table
			}
		}
		registry.mu.Unlock()
	}
	return table, nil
}

// moduleMessagesFor returns the shared, read-only table of a locale's module
// files.
func (registry *Registry) moduleMessagesFor(locale string) (map[string]string, error) {
	if !validLocale(locale) {
		return nil, fmt.Errorf("assets: invalid locale %q", locale)
	}
	// Development assets are read from disk and may change between requests.
	cacheable := os.Getenv("AULA_DEV") != "true"
	registry.mu.RLock()
	cached, generation := registry.base[locale], registry.generation
	registry.mu.RUnlock()
	if cached != nil && cacheable {
		return cached, nil
	}
	result := make(map[string]string)
	for _, module := range registry.Modules() {
		file, err := registry.Open(module, path.Join("locales", locale+".json"))
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			return nil, err
		}
		var messages map[string]string
		decodeErr := json.NewDecoder(file).Decode(&messages)
		closeErr := file.Close()
		if decodeErr != nil {
			return nil, fmt.Errorf("assets: decode %s locale for %s: %w", locale, module, decodeErr)
		}
		if closeErr != nil {
			return nil, closeErr
		}
		for key, value := range messages {
			if _, exists := result[key]; exists {
				return nil, fmt.Errorf("assets: duplicate translation key %q in locale %s", key, locale)
			}
			result[key] = value
		}
	}
	if cacheable && (len(result) > 0 || registry.BuiltinLocale(locale)) {
		registry.mu.Lock()
		// A module registered or removed meanwhile makes this table stale.
		if registry.generation == generation {
			if registry.base == nil {
				registry.base = map[string]map[string]string{}
			}
			registry.base[locale] = result
		}
		registry.mu.Unlock()
	}
	return result, nil
}

// ExtensionURLs returns registered module extension entry points.
func (registry *Registry) ExtensionURLs(prefix string) []string {
	urls := make([]string, 0)
	for _, module := range registry.Modules() {
		file, err := registry.Open(module, "ext/index.js")
		if err != nil {
			continue
		}
		_ = file.Close()
		urls = append(urls, strings.TrimRight(prefix, "/")+"/"+module+"/ext/index.js")
	}
	return urls
}

// MatchLocaleStrict matches a raw locale or Accept-Language header against enabled locales
// using a generation-cached language.Matcher and a bounded header lookup cache.
// Unlike MatchLocale, it returns ("", false) when no enabled locale actually matches
// (confidence == language.No), so multi-source language resolution can fall through without truncation.
func (registry *Registry) MatchLocaleStrict(acceptLanguage string) (string, bool) {
	raw := strings.TrimSpace(acceptLanguage)
	if raw == "" {
		return "", false
	}
	cacheable := os.Getenv("AULA_DEV") != "true"
	names, set, matcher, gen := registry.localeMatcher(cacheable)
	if _, exact := set[raw]; exact {
		return raw, true
	}
	if cacheable && len(raw) <= maxMatchCacheKeyLen {
		registry.mu.RLock()
		if registry.matchCacheGen == gen && registry.matchCache != nil {
			if entry, hit := registry.matchCache[raw]; hit {
				registry.mu.RUnlock()
				return entry.locale, entry.ok
			}
		}
		registry.mu.RUnlock()
	}

	normalized := raw
	if strings.Contains(raw, "_") {
		normalized = strings.ReplaceAll(raw, "_", "-")
		if _, exact := set[normalized]; exact {
			registry.storeMatchCache(cacheable, gen, raw, normalized, true)
			return normalized, true
		}
	}
	tags, _, err := language.ParseAcceptLanguage(normalized)
	if err != nil || len(tags) == 0 {
		registry.storeMatchCache(cacheable, gen, raw, "", false)
		return "", false
	}
	_, index, conf := matcher.Match(tags...)
	if conf != language.No && index >= 0 && index < len(names) {
		matched := names[index]
		registry.storeMatchCache(cacheable, gen, raw, matched, true)
		return matched, true
	}
	registry.storeMatchCache(cacheable, gen, raw, "", false)
	return "", false
}

func (registry *Registry) storeMatchCache(cacheable bool, gen uint64, raw, locale string, ok bool) {
	if !cacheable || len(raw) > maxMatchCacheKeyLen {
		return
	}
	registry.mu.Lock()
	if registry.generation == gen {
		if registry.matchCacheGen != gen || registry.matchCache == nil {
			registry.matchCacheGen = gen
			registry.matchCache = make(map[string]matchCacheEntry, 16)
		}
		if len(registry.matchCache) < maxMatchCacheEntries {
			registry.matchCache[raw] = matchCacheEntry{locale: locale, ok: ok}
		}
	}
	registry.mu.Unlock()
}

// MatchLocale matches a raw locale or Accept-Language header against enabled locales,
// falling back to FallbackLocale when nothing matches.
func (registry *Registry) MatchLocale(acceptLanguage string) string {
	if matched, ok := registry.MatchLocaleStrict(acceptLanguage); ok {
		return matched
	}
	return FallbackLocale
}

func (registry *Registry) localeMatcher(cacheable bool) ([]string, map[string]struct{}, language.Matcher, uint64) {
	registry.mu.RLock()
	if cacheable && registry.matcher != nil && registry.matcherGen == registry.generation {
		names, set, m, gen := registry.matcherNames, registry.matcherSet, registry.matcher, registry.matcherGen
		registry.mu.RUnlock()
		return names, set, m, gen
	}
	gen := registry.generation
	registry.mu.RUnlock()

	enabled := registry.Locales()
	names := make([]string, 0, len(enabled)+1)
	tags := make([]language.Tag, 0, len(enabled)+1)
	set := make(map[string]struct{}, len(enabled)+1)
	names = append(names, FallbackLocale)
	tags = append(tags, language.AmericanEnglish)
	set[FallbackLocale] = struct{}{}
	for _, locale := range enabled {
		if locale == FallbackLocale {
			continue
		}
		names = append(names, locale)
		tags = append(tags, language.Make(locale))
		set[locale] = struct{}{}
	}
	m := language.NewMatcher(tags)

	if cacheable {
		registry.mu.Lock()
		if registry.generation == gen {
			registry.matcherGen = gen
			registry.matcherNames = names
			registry.matcherSet = set
			registry.matcher = m
		}
		registry.mu.Unlock()
	}
	return names, set, m, gen
}

// ModuleLocaleFiles reads all embedded locales/*.json tables belonging to one module.
func (registry *Registry) ModuleLocaleFiles(module string) map[string]map[string]string {
	out := map[string]map[string]string{}
	filesystem, err := registry.FS(module)
	if err != nil {
		return out
	}
	entries, err := fs.ReadDir(filesystem, "locales")
	if err != nil {
		return out
	}
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".json") {
			continue
		}
		locale := strings.TrimSuffix(name, ".json")
		if !validLocale(locale) {
			continue
		}
		data, err := fs.ReadFile(filesystem, path.Join("locales", name))
		if err != nil {
			continue
		}
		table := map[string]string{}
		if err := json.Unmarshal(data, &table); err != nil {
			continue
		}
		out[locale] = table
	}
	return out
}

// OverrideKeys returns a copy of host-configured translation overrides for locale.
func (registry *Registry) OverrideKeys(locale string) map[string]string {
	registry.mu.RLock()
	defer registry.mu.RUnlock()
	src := registry.languages.overrides[locale]
	if len(src) == 0 {
		return nil
	}
	return maps.Clone(src)
}

func validModule(module string) bool {
	return module != "" && module != "." && fs.ValidPath(module) && !strings.Contains(module, "/")
}

// ValidLocale reports whether a name can be a locale: letters and digits in
// groups joined by single hyphens, which also keeps it safe as a file name.
func ValidLocale(locale string) bool { return validLocale(locale) }

func validLocale(locale string) bool {
	if locale == "" || strings.HasPrefix(locale, "-") || strings.HasSuffix(locale, "-") || strings.Contains(locale, "--") {
		return false
	}
	for _, char := range locale {
		if char != '-' && (char < '0' || char > '9') && (char < 'A' || char > 'Z') && (char < 'a' || char > 'z') {
			return false
		}
	}
	return true
}
