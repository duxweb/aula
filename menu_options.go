package aula

import (
	"context"
	"errors"
	"github.com/duxweb/aula/menu"
)

// MenuParentOption identifies a visible navigation group node in the current menu tree.
type MenuParentOption struct {
	Value    string             `json:"value"`
	Label    string             `json:"label"`
	Children []MenuParentOption `json:"children,omitempty"`
}

// MenuParentOptions returns localized hierarchical menu groups for a cascader selector.
func (kit *Kit) MenuParentOptions(ctx context.Context, locale string) ([]MenuParentOption, error) {
	nodes, err := Request(ctx, kit, MenuTree, struct{}{})
	if err != nil && !errors.Is(err, ErrNoHandler) {
		return nil, err
	}
	if nodes == nil {
		nodes = menu.FromItems(kit.MenuRegistry().Items())
	}
	type label struct{ key, text string }
	labels := map[string]label{}
	var presets func([]*menu.Item)
	presets = func(entries []*menu.Item) {
		for _, i := range entries {
			labels[i.Alias] = label{i.TitleKey, i.Title}
			presets(i.ChildItems)
		}
	}
	presets(kit.MenuRegistry().Items())
	t := kit.TranslatorFor(locale)
	var walk func([]*menu.Node) []MenuParentOption
	walk = func(entries []*menu.Node) []MenuParentOption {
		choices := []MenuParentOption{}
		for _, n := range entries {
			if n == nil || n.Kind != menu.Group || n.Hidden {
				continue
			}
			v := n.Name()
			name, ok := n.Title(locale)
			if !ok {
				name = n.AnyTitle()
			}
			if name == "" {
				l := labels[n.PresetKey]
				name = t(l.key, l.text)
			}
			if name == "" {
				name = v
			}
			choices = append(choices, MenuParentOption{
				Value:    v,
				Label:    name,
				Children: walk(n.Children),
			})
		}
		return choices
	}
	return walk(nodes), nil
}
