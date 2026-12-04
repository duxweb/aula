package aula

import (
	"context"
	"errors"
	"sort"
	"strings"

	"github.com/duxweb/runa/event"
)

// AssistantMentionsEvent collects @ reference tabs for the admin assistant composer.
// Modules (including process plugins) listen on this event or call Kit.AddAssistantMention
// so readers can @-reference records (e.g. users, orders, knowledge bases) in chat.
const AssistantMentionsEvent = "aula.assistant.mentions"

// AssistantMentionSource mirrors Lumi's strict OptionsSource schema for server-searched @ tabs.
type AssistantMentionSource struct {
	Resource         string           `json:"resource"`
	DataProviderName string           `json:"dataProviderName,omitempty"`
	Meta             map[string]any   `json:"meta,omitempty"`
	Filters          []map[string]any `json:"filters,omitempty"`
	LabelField       string           `json:"labelField,omitempty"`
	ValueField       string           `json:"valueField,omitempty"`
	DescriptionField string           `json:"descriptionField,omitempty"`
	AvatarField      string           `json:"avatarField,omitempty"`
	ImageField       string           `json:"imageField,omitempty"`
	SearchField      string           `json:"searchField,omitempty"`
	PageSize         int              `json:"pageSize,omitempty"`
}

// AssistantMentionOption is a static item offered under an @ tab when no remote Source is set.
type AssistantMentionOption struct {
	Value       any    `json:"value"`
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
	Avatar      string `json:"avatar,omitempty"`
	Image       string `json:"image,omitempty"`
	Type        string `json:"type,omitempty"`
}

// AssistantMention registers one @ tab (backed by a remote resource Source or static Options)
// in the admin assistant composer.
type AssistantMention struct {
	// Value is the tab identifier, unique across modules (e.g. "users", "orders", "knowledge").
	// Picked items arrive in chat context with id "<value>:<recordId>".
	Value string `json:"value"`
	// Label is the display text shown on the tab when LabelKey is not set.
	Label string `json:"label"`
	// LabelKey is an optional i18n message key translated by the frontend when set.
	LabelKey string `json:"label_key,omitempty"`
	// Icon is an optional Lumi icon name shown in the picker.
	Icon string `json:"icon,omitempty"`
	// Sort orders tabs; smaller numbers appear first.
	Sort int `json:"sort,omitempty"`
	// Permission hides this tab unless the signed-in reader holds it.
	Permission string `json:"permission,omitempty"`
	// Source configures server-side search through Lumi's DataProvider (preferred for dynamic records).
	Source *AssistantMentionSource `json:"source,omitempty"`
	// Options supplies static entries when Source is nil.
	Options []AssistantMentionOption `json:"options,omitempty"`
	// Module is filled in with the registering module.
	Module string `json:"module,omitempty"`
}

// AssistantMentions is the event payload modules append their @ tabs to.
type AssistantMentions struct {
	Items []AssistantMention `json:"items"`
}

// AddAssistantMention registers an @ reference tab for the admin assistant composer.
// It listens on AssistantMentionsEvent so built-in modules and plugin processes extend
// the picker through the same event contract.
func (kit *Kit) AddAssistantMention(mention AssistantMention) error {
	mention.Value = strings.TrimSpace(mention.Value)
	if mention.Value == "" {
		return errors.New("aula: an assistant mention needs a value")
	}
	hasSource := mention.Source != nil && strings.TrimSpace(mention.Source.Resource) != ""
	if !hasSource && len(mention.Options) == 0 {
		return errors.New("aula: an assistant mention needs a source resource or static options")
	}
	if strings.TrimSpace(mention.Label) == "" && strings.TrimSpace(mention.LabelKey) == "" {
		mention.Label = mention.Value
	}
	mention.Module = kit.module
	kit.Events().On(AssistantMentionsEvent, func(_ context.Context, item *event.EventOf[*AssistantMentions]) error {
		if item.Payload != nil {
			item.Payload.Items = append(item.Payload.Items, mention)
		}
		return nil
	}, event.ListenerName(kit.module+".assistant.mention."+mention.Value))
	return nil
}

// CollectAssistantMentions asks every module for its assistant @ tabs, filters them
// by the reader's permissions, deduplicates by Value (last registration wins), and
// returns them in display order.
func (kit *Kit) CollectAssistantMentions(ctx context.Context, can func(permission string) bool) ([]AssistantMention, error) {
	payload := &AssistantMentions{}
	if err := kit.Events().Emit(ctx, AssistantMentionsEvent, payload); err != nil {
		return nil, err
	}
	deduped := make([]AssistantMention, 0, len(payload.Items))
	indexByValue := make(map[string]int, len(payload.Items))
	for _, entry := range payload.Items {
		entry.Value = strings.TrimSpace(entry.Value)
		if entry.Value == "" {
			continue
		}
		if entry.Permission != "" && (can == nil || !can(entry.Permission)) {
			continue
		}
		if idx, exists := indexByValue[entry.Value]; exists {
			deduped[idx] = entry
			continue
		}
		indexByValue[entry.Value] = len(deduped)
		deduped = append(deduped, entry)
	}
	sort.SliceStable(deduped, func(i, j int) bool {
		if deduped[i].Sort != deduped[j].Sort {
			return deduped[i].Sort < deduped[j].Sort
		}
		return deduped[i].Value < deduped[j].Value
	})
	return deduped, nil
}

// AssistantMentionsManifest converts collected mentions into the strict JSON object
// expected by Lumi Admin's app.assistant.mentions schema, or nil when empty.
func AssistantMentionsManifest(items []AssistantMention) map[string]any {
	if len(items) == 0 {
		return nil
	}
	types := make([]map[string]any, 0, len(items))
	sources := map[string]any{}
	options := make([]map[string]any, 0)
	for _, item := range items {
		label := strings.TrimSpace(item.LabelKey)
		if label == "" {
			label = strings.TrimSpace(item.Label)
		}
		if label == "" {
			label = item.Value
		}
		entry := map[string]any{
			"value": item.Value,
			"label": label,
		}
		if icon := strings.TrimSpace(item.Icon); icon != "" {
			entry["icon"] = icon
		}
		types = append(types, entry)
		if item.Source != nil && strings.TrimSpace(item.Source.Resource) != "" {
			src := map[string]any{
				"resource": strings.TrimSpace(item.Source.Resource),
			}
			if item.Source.DataProviderName != "" {
				src["dataProviderName"] = item.Source.DataProviderName
			}
			if len(item.Source.Meta) > 0 {
				src["meta"] = item.Source.Meta
			}
			if len(item.Source.Filters) > 0 {
				src["filters"] = item.Source.Filters
			}
			if item.Source.LabelField != "" {
				src["labelField"] = item.Source.LabelField
			}
			if item.Source.ValueField != "" {
				src["valueField"] = item.Source.ValueField
			}
			if item.Source.DescriptionField != "" {
				src["descriptionField"] = item.Source.DescriptionField
			}
			if item.Source.AvatarField != "" {
				src["avatarField"] = item.Source.AvatarField
			}
			if item.Source.ImageField != "" {
				src["imageField"] = item.Source.ImageField
			}
			if item.Source.SearchField != "" {
				src["searchField"] = item.Source.SearchField
			}
			if item.Source.PageSize > 0 {
				src["pageSize"] = item.Source.PageSize
			}
			sources[item.Value] = src
		}
		for _, opt := range item.Options {
			if opt.Value == nil || strings.TrimSpace(opt.Label) == "" {
				continue
			}
			optType := strings.TrimSpace(opt.Type)
			if optType == "" {
				optType = item.Value
			}
			out := map[string]any{
				"value": opt.Value,
				"label": opt.Label,
				"type":  optType,
			}
			if opt.Description != "" {
				out["description"] = opt.Description
			}
			if opt.Avatar != "" {
				out["avatar"] = opt.Avatar
			}
			if opt.Image != "" {
				out["image"] = opt.Image
			}
			options = append(options, out)
		}
	}
	manifest := map[string]any{
		"types": types,
	}
	if len(sources) > 0 {
		manifest["sources"] = sources
	}
	if len(options) > 0 {
		manifest["options"] = options
	}
	return manifest
}
