package aula

import (
	"context"
	"errors"
	"sort"
	"strings"

	"github.com/duxweb/runa/event"
)

// DashboardWidgetsEvent collects summary widgets contributed by modules to the
// default admin dashboard. Built-in modules and plugin processes extend the
// home dashboard through Kit.AddDashboardWidget.
const DashboardWidgetsEvent = "aula.dashboard.widgets"

// DashboardWidgetItem is one compact metric or status entry inside a module widget.
type DashboardWidgetItem struct {
	Key            string         `json:"key"`
	Label          string         `json:"label,omitempty"`
	LabelKey       string         `json:"labelKey,omitempty"`
	Value          string         `json:"value,omitempty"`
	ValueKey       string         `json:"valueKey,omitempty"`
	ValueParams    map[string]any `json:"valueParams,omitempty"`
	Tone           string         `json:"tone,omitempty"`
	Description    string         `json:"description,omitempty"`
	DescriptionKey string         `json:"descriptionKey,omitempty"`
	Href           string         `json:"href,omitempty"`
}

// DashboardWidget describes one module summary card rendered on the default dashboard.
type DashboardWidget struct {
	ID             string                `json:"id"`
	Module         string                `json:"module,omitempty"`
	Title          string                `json:"title,omitempty"`
	TitleKey       string                `json:"titleKey,omitempty"`
	Description    string                `json:"description,omitempty"`
	DescriptionKey string                `json:"descriptionKey,omitempty"`
	Icon           string                `json:"icon,omitempty"`
	Sort           int                   `json:"sort,omitempty"`
	Span           string                `json:"span,omitempty"`
	Permission     string                `json:"permission,omitempty"`
	Href           string                `json:"href,omitempty"`
	ActionLabel    string                `json:"actionLabel,omitempty"`
	ActionLabelKey string                `json:"actionLabelKey,omitempty"`
	Tone           string                `json:"tone,omitempty"`
	Items          []DashboardWidgetItem `json:"items,omitempty"`
}

// DashboardWidgets is the event payload modules append their summary widgets to.
type DashboardWidgets struct {
	Days  int                     `json:"days"`
	Can   func(string) bool       `json:"-"`
	Items []DashboardWidget       `json:"items"`
}

// AddDashboardWidget registers a dynamic summary card for the default admin dashboard.
// When permission is non-empty, build is skipped unless the signed-in reader holds it.
// Errors returned by build are logged and skipped so one module never breaks the home page.
func (kit *Kit) AddDashboardWidget(id, permission string, build func(ctx context.Context, days int) (*DashboardWidget, error)) error {
	id = strings.TrimSpace(id)
	permission = strings.TrimSpace(permission)
	if id == "" {
		return errors.New("aula: a dashboard widget needs an id")
	}
	if build == nil {
		return errors.New("aula: a dashboard widget needs a builder function")
	}
	moduleName := kit.module
	kit.Events().On(DashboardWidgetsEvent, func(ctx context.Context, item *event.EventOf[*DashboardWidgets]) error {
		if item.Payload == nil {
			return nil
		}
		if permission != "" && item.Payload.Can != nil && !item.Payload.Can(permission) {
			return nil
		}
		widget, err := build(ctx, item.Payload.Days)
		if err != nil {
			kit.Logger().Warn("dashboard widget skipped", "widget", id, "error", err)
			return nil
		}
		if widget == nil {
			return nil
		}
		entry := *widget
		if strings.TrimSpace(entry.ID) == "" {
			entry.ID = id
		}
		if entry.Module == "" {
			entry.Module = moduleName
		}
		if entry.Permission == "" {
			entry.Permission = permission
		}
		item.Payload.Items = append(item.Payload.Items, entry)
		return nil
	}, event.ListenerName(moduleName+".dashboard.widget."+id))
	return nil
}

// CollectDashboardWidgets asks every registered module for its dashboard widgets,
// filters them by the reader's permissions, deduplicates by ID (last wins), and
// returns them sorted by Sort ascending then ID ascending.
func (kit *Kit) CollectDashboardWidgets(ctx context.Context, days int, can func(permission string) bool) ([]DashboardWidget, error) {
	if days <= 0 {
		days = 14
	}
	payload := &DashboardWidgets{Days: days, Can: can}
	if err := kit.Events().Emit(ctx, DashboardWidgetsEvent, payload); err != nil {
		return nil, err
	}
	deduped := make([]DashboardWidget, 0, len(payload.Items))
	indexByID := make(map[string]int, len(payload.Items))
	for _, entry := range payload.Items {
		entry.ID = strings.TrimSpace(entry.ID)
		if entry.ID == "" {
			continue
		}
		if entry.Permission != "" && (can == nil || !can(entry.Permission)) {
			continue
		}
		if idx, exists := indexByID[entry.ID]; exists {
			deduped[idx] = entry
			continue
		}
		indexByID[entry.ID] = len(deduped)
		deduped = append(deduped, entry)
	}
	sort.SliceStable(deduped, func(i, j int) bool {
		if deduped[i].Sort != deduped[j].Sort {
			return deduped[i].Sort < deduped[j].Sort
		}
		return deduped[i].ID < deduped[j].ID
	})
	return deduped, nil
}
