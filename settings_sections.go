package aula

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strings"

	"github.com/duxweb/runa/event"
)

// SettingsSection is a module's section of the system settings page: an entry
// in its section list, the cards shown while it is chosen, and the settings
// those cards edit. Sections reach the page by event, so a plugin process
// adds one the same way a built-in module does.
type SettingsSection struct {
	// Name is the section's value, unique across modules, such as "ai".
	Name           string `json:"name"`
	Label          string `json:"label"`
	LabelKey       string `json:"label_key,omitempty"`
	Description    string `json:"description,omitempty"`
	DescriptionKey string `json:"description_key,omitempty"`
	Icon           string `json:"icon,omitempty"`
	// Sort orders the sections; the system's own use 0 to 99.
	Sort int `json:"sort,omitempty"`
	// Page is a JSON Spec fragment in the module's assets, by convention
	// under settings/ (pages/ holds whole pages only):
	// {"state": {...}, "elements": {...}, "children": ["<element id>", ...]}.
	// The children are the section's cards, usually SettingsForm elements.
	Page string `json:"page,omitempty"`
	// Fragment is the same fragment inline, for a module without assets.
	Fragment json.RawMessage `json:"fragment,omitempty"`
	// Settings are what the section's forms edit through the shared
	// endpoint, GET/PUT /system/preferences/{group}: a SettingsForm with
	// resource "system/preferences" and id "<group>" edits every setting
	// whose key starts with "<group>.". Only these groups are editable there.
	Settings []SettingDefinition `json:"settings,omitempty"`
	// Permission hides the section, and refuses its groups, without it.
	Permission string `json:"permission,omitempty"`
	// Module is filled in with the registering module.
	Module string `json:"module"`
}

// SettingsSections is the payload modules add their sections to.
type SettingsSections struct {
	Sections []SettingsSection `json:"sections"`
}

// SettingsValidation is the payload of a settings save: the group, its
// values as they will be stored, and the errors listeners add by field.
type SettingsValidation struct {
	Group  string            `json:"group"`
	Values map[string]string `json:"values"`
	Errors map[string]string `json:"errors,omitempty"`
}

const (
	// SettingsSectionsEvent collects the settings page's sections.
	SettingsSectionsEvent = "aula.settings.sections"
	// SettingsValidateEvent checks a settings group before it is saved.
	SettingsValidateEvent = "aula.settings.validate"
)

// SettingGroup splits a setting key into its group and field.
func SettingGroup(key string) (group, field string) {
	group, field, _ = strings.Cut(key, ".")
	return group, field
}

// AddSettingsSection adds a section to the system settings page for the
// current module and declares the settings it edits.
func (kit *Kit) AddSettingsSection(section SettingsSection) error {
	if section.Name == "" || (section.Page == "" && len(section.Fragment) == 0) {
		return errors.New("aula: a settings section needs a name and a page")
	}
	if section.Label == "" {
		section.Label = section.Name
	}
	for _, setting := range section.Settings {
		if group, field := SettingGroup(setting.Key); group == "" || field == "" {
			return errors.New("aula: a settings section's keys read <group>.<field>")
		}
	}
	if len(section.Settings) > 0 {
		if err := kit.Settings().Register(section.Settings...); err != nil {
			return err
		}
	}
	section.Module = kit.module
	kit.Events().On(SettingsSectionsEvent, func(_ context.Context, item *event.EventOf[*SettingsSections]) error {
		if item.Payload != nil {
			item.Payload.Sections = append(item.Payload.Sections, section)
		}
		return nil
	}, event.ListenerName(kit.module+".settings."+section.Name))
	return nil
}

// ValidateSettings checks a settings group before it is saved: check
// receives the values to store, by full key, and returns messages by field.
func (kit *Kit) ValidateSettings(group string, check func(ctx context.Context, values map[string]string) map[string]string) {
	kit.Events().On(SettingsValidateEvent, func(ctx context.Context, item *event.EventOf[*SettingsValidation]) error {
		if item.Payload == nil || item.Payload.Group != group {
			return nil
		}
		for field, message := range check(ctx, item.Payload.Values) {
			if item.Payload.Errors == nil {
				item.Payload.Errors = map[string]string{}
			}
			item.Payload.Errors[field] = message
		}
		return nil
	}, event.ListenerName(kit.module+".settings.validate."+group))
}

// CollectSettingsSections asks every module for its settings sections, in
// display order.
func (kit *Kit) CollectSettingsSections(ctx context.Context) ([]SettingsSection, error) {
	payload := &SettingsSections{}
	if err := kit.Events().Emit(ctx, SettingsSectionsEvent, payload); err != nil {
		return nil, err
	}
	items := payload.Sections
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].Sort != items[j].Sort {
			return items[i].Sort < items[j].Sort
		}
		return items[i].Name < items[j].Name
	})
	return items, nil
}

// CheckSettings runs every module's checks on a group about to be saved and
// returns the messages by field.
func (kit *Kit) CheckSettings(ctx context.Context, group string, values map[string]string) (map[string]string, error) {
	payload := &SettingsValidation{Group: group, Values: values}
	if err := kit.Events().Emit(ctx, SettingsValidateEvent, payload); err != nil {
		return nil, err
	}
	return payload.Errors, nil
}
