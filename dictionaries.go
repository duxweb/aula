package aula

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"sort"

	"github.com/duxweb/runa/route"
)

// A dictionary is a named list of options that records store by value, such
// as a customer's source or a ticket's type. A module declares the ones its
// code relies on; administrators add their own, add entries to any of them,
// and rename, recolour, reorder or disable an entry. Pages read them by code:
// a select with `"source": {"dictionary": "crm.customer_source"}`, a table
// column with `"dictionary": "crm.customer_source"`.

// DictionaryTones are the colours an entry may show in, as a badge.
var DictionaryTones = []string{"neutral", "primary", "success", "warning", "danger", "info"}

var (
	dictionaryCodePattern  = regexp.MustCompile(`^[a-z][a-z0-9_]*(\.[a-z0-9_]+)*$`)
	dictionaryValuePattern = regexp.MustCompile(`^[A-Za-z0-9_.:-]+$`)
)

// ValidDictionaryCode reports whether code can name a dictionary: lowercase
// segments joined by dots, such as crm.customer_source, at most 64 bytes.
func ValidDictionaryCode(code string) bool {
	return len(code) <= 64 && dictionaryCodePattern.MatchString(code)
}

// ValidDictionaryValue reports whether value can be an entry's value: letters,
// digits, _ . : and -, at most 64 bytes. Records store it, so it is plain.
func ValidDictionaryValue(value string) bool {
	return len(value) <= 64 && dictionaryValuePattern.MatchString(value)
}

// DictionaryEntry is one option of a dictionary.
type DictionaryEntry struct {
	// Value is what a record stores. It stays the same once records use it.
	Value string `json:"value"`
	// Label is the default text; LabelKey translates it from the module's locale files.
	Label    string `json:"label"`
	LabelKey string `json:"label_key,omitempty"`
	// Labels are texts an administrator entered, by locale. They win over Label.
	Labels map[string]string `json:"labels,omitempty"`
	// Tone colours the entry where it shows as a badge; one of DictionaryTones, neutral when empty.
	Tone string `json:"tone,omitempty"`
	Sort int    `json:"sort"`
	// Disabled keeps the entry out of choices. Records that store it still show its label.
	Disabled bool `json:"disabled,omitempty"`
}

// Text is the label the entry shows in a locale: the text entered for that
// locale, then the translated default, then a text entered for another
// locale, then the value.
func (entry DictionaryEntry) Text(locale string, translate Translate) string {
	if text := entry.Labels[locale]; text != "" {
		return text
	}
	if text := translate(entry.LabelKey, entry.Label); text != "" {
		return text
	}
	if text := entry.Labels["en-US"]; text != "" {
		return text
	}
	locales := make([]string, 0, len(entry.Labels))
	for name := range entry.Labels {
		locales = append(locales, name)
	}
	sort.Strings(locales)
	for _, name := range locales {
		if text := entry.Labels[name]; text != "" {
			return text
		}
	}
	return entry.Value
}

// DictionaryDefinition declares a dictionary a module relies on. Its code
// and its entries' values cannot be deleted in the admin; their labels,
// tones, order and availability can be changed.
type DictionaryDefinition struct {
	// Code names the dictionary, such as crm.customer_source; see ValidDictionaryCode.
	Code string `json:"code"`
	// Label is the dictionary's name; LabelKey translates it.
	Label    string            `json:"label"`
	LabelKey string            `json:"label_key,omitempty"`
	Entries  []DictionaryEntry `json:"entries"`
	// Module is the module that declared it; Register sets it.
	Module string `json:"module"`
}

// Dictionaries reads and declares dictionaries.
type Dictionaries struct{ kit *Kit }

func (kit *Kit) Dictionaries() *Dictionaries { return &Dictionaries{kit: kit} }

// Register declares dictionaries for the current module.
func (dicts *Dictionaries) Register(definitions ...DictionaryDefinition) error {
	registry := dicts.kit.definitions
	registry.mu.Lock()
	defer registry.mu.Unlock()
	seen := map[string]bool{}
	for _, item := range definitions {
		if !ValidDictionaryCode(item.Code) || seen[item.Code] {
			return fmt.Errorf("aula: dictionary code %q is invalid or repeated", item.Code)
		}
		if _, exists := registry.dictionaries[item.Code]; exists {
			return fmt.Errorf("aula: dictionary %s is already defined", item.Code)
		}
		seen[item.Code] = true
		values := map[string]bool{}
		for _, entry := range item.Entries {
			if !ValidDictionaryValue(entry.Value) || values[entry.Value] {
				return fmt.Errorf("aula: dictionary %s: entry value %q is invalid or repeated", item.Code, entry.Value)
			}
			if entry.Tone != "" && !slices.Contains(DictionaryTones, entry.Tone) {
				return fmt.Errorf("aula: dictionary %s: entry %s has an unknown tone %q", item.Code, entry.Value, entry.Tone)
			}
			values[entry.Value] = true
		}
	}
	for _, item := range definitions {
		item.Entries = cloneDictionaryEntries(item.Entries)
		item.Module = dicts.kit.module
		registry.dictionaries[item.Code] = item
	}
	return nil
}

// Definitions returns every declared dictionary, by code.
func (dicts *Dictionaries) Definitions() []DictionaryDefinition {
	registry := dicts.kit.definitions
	registry.mu.RLock()
	defer registry.mu.RUnlock()
	items := make([]DictionaryDefinition, 0, len(registry.dictionaries))
	for _, item := range registry.dictionaries {
		item.Entries = cloneDictionaryEntries(item.Entries)
		items = append(items, item)
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Code < items[j].Code })
	return items
}

// Definition returns a declared dictionary.
func (dicts *Dictionaries) Definition(code string) (DictionaryDefinition, bool) {
	registry := dicts.kit.definitions
	registry.mu.RLock()
	defer registry.mu.RUnlock()
	item, ok := registry.dictionaries[code]
	item.Entries = cloneDictionaryEntries(item.Entries)
	return item, ok
}

// Get returns a dictionary's entries in order, disabled ones included: the
// declared entries with the administrator's changes, then the entries an
// administrator added. Without the system module it is the declared entries.
func (dicts *Dictionaries) Get(ctx context.Context, code string) ([]DictionaryEntry, error) {
	stored, err := Request(ctx, dicts.kit, DictionariesGet, code)
	if err != nil && !errors.Is(err, ErrNoHandler) {
		return nil, err
	}
	definition, _ := dicts.Definition(code)
	return MergeDictionary(definition.Entries, stored), nil
}

// Has reports whether value is an enabled entry of the dictionary, for
// validating what a form sends.
func (dicts *Dictionaries) Has(ctx context.Context, code, value string) (bool, error) {
	entries, err := dicts.Get(ctx, code)
	if err != nil {
		return false, err
	}
	for _, entry := range entries {
		if entry.Value == value {
			return !entry.Disabled, nil
		}
	}
	return false, nil
}

// MergeDictionary lays stored entries over declared ones. A stored entry
// with a declared value changes that entry: its labels and tone when set,
// its order and availability always. The others are added. The result is
// ordered by Sort, declared entries first among equals.
func MergeDictionary(declared, stored []DictionaryEntry) []DictionaryEntry {
	result := cloneDictionaryEntries(declared)
	index := make(map[string]int, len(result))
	for i, entry := range result {
		index[entry.Value] = i
	}
	for _, entry := range stored {
		i, ok := index[entry.Value]
		if !ok {
			entry.Labels = maps.Clone(entry.Labels)
			index[entry.Value] = len(result)
			result = append(result, entry)
			continue
		}
		base := &result[i]
		if len(entry.Labels) > 0 {
			base.Labels = maps.Clone(entry.Labels)
		}
		if entry.Tone != "" {
			base.Tone = entry.Tone
		}
		base.Sort, base.Disabled = entry.Sort, entry.Disabled
	}
	sort.SliceStable(result, func(i, j int) bool { return result[i].Sort < result[j].Sort })
	return result
}

func cloneDictionaryEntries(entries []DictionaryEntry) []DictionaryEntry {
	cloned := append([]DictionaryEntry(nil), entries...)
	for i := range cloned {
		cloned[i].Labels = maps.Clone(cloned[i].Labels)
	}
	return cloned
}

// registerDictionaryRoutes serves the options of a dictionary to every
// signed-in administrator: a form that offers them must not need the
// permission to edit dictionaries.
func (kit *Kit) registerDictionaryRoutes() {
	kit.admin.Get("/dictionaries/{code}", func(ctx *route.Context) error {
		code := ctx.Param[string]("code")
		if !ValidDictionaryCode(code) {
			return ctx.Error(http.StatusNotFound, "Dictionary not found")
		}
		entries, err := kit.Dictionaries().Get(ctx.Context(), code)
		if err != nil {
			return err
		}
		locale := kit.Locale(ctx.Request().Header.Get("Accept-Language"))
		translate := kit.TranslatorFor(locale)
		rows := make([]map[string]any, 0, len(entries))
		for _, entry := range entries {
			tone := entry.Tone
			if tone == "" {
				tone = "neutral"
			}
			rows = append(rows, map[string]any{"value": entry.Value, "label": entry.Text(locale, translate), "tone": tone, "disabled": entry.Disabled})
		}
		ctx.Response().Header().Set("Cache-Control", "no-store")
		return ctx.JSON(map[string]any{"data": rows, "meta": map[string]any{"total": len(rows)}})
	}).Name("aula.dictionary.options").Meta("module", "aula").Summary("Read the options of a dictionary").SkipPermission()
}
