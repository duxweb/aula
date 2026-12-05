package menu

import (
	"strconv"
	"strings"
)

// NodeKind identifies the kind of a stored navigation node.
type NodeKind string

const (
	Group  NodeKind = "group"
	Route  NodeKind = "route"
	Link   NodeKind = "link"
	Iframe NodeKind = "iframe"
)

// Custom is the source of nodes created by an administrator.
const Custom = "custom"

// Node is one entry of the navigation tree administrators manage. A route
// node names a registered page route; its title and icon are inherited from
// that route until an administrator sets them.
type Node struct {
	ID   uint64   `json:"id"`
	Kind NodeKind `json:"kind"`
	// Route is the page route name of a route node.
	Route string `json:"route,omitempty"`
	// PresetKey is the directory alias of a group seeded from a declaration.
	PresetKey string `json:"preset_key,omitempty"`
	// Source is the module that declared the node, or Custom.
	Source string `json:"source,omitempty"`
	// Titles holds the titles an administrator entered, by locale. Empty
	// means the title is inherited.
	Titles   map[string]string `json:"titles,omitempty"`
	Icon     string            `json:"icon,omitempty"`
	URL      string            `json:"url,omitempty"`
	Sort     int               `json:"sort"`
	Hidden   bool              `json:"hidden,omitempty"`
	Children []*Node           `json:"children,omitempty"`
}

// Name is the node's stable identifier in a navigation document.
func (node *Node) Name() string {
	return node.NameOr("menu.0")
}

// NameOr returns the route, preset or stored identifier, using fallback only
// for a transient node that has none of those identifiers.
func (node *Node) NameOr(fallback string) string {
	switch {
	case node.Kind == Route && node.Route != "":
		return node.Route
	case node.PresetKey != "":
		return node.PresetKey
	case node.ID != 0:
		return "menu." + strconv.FormatUint(node.ID, 10)
	default:
		return fallback
	}
}

// Title picks the administrator's title for locale. Without one for that
// locale it reports false, so the caller can fall back to the inherited title.
func (node *Node) Title(locale string) (string, bool) {
	title := strings.TrimSpace(node.Titles[locale])
	return title, title != ""
}

// AnyTitle returns an entered title in another locale, English first.
func (node *Node) AnyTitle() string {
	if title := strings.TrimSpace(node.Titles["en-US"]); title != "" {
		return title
	}
	best := ""
	for locale, title := range node.Titles {
		if strings.TrimSpace(title) == "" {
			continue
		}
		// Map order is random; the lowest locale name keeps the choice stable.
		if best == "" || locale < best {
			best = locale
		}
	}
	return strings.TrimSpace(node.Titles[best])
}

// FromItems turns preset declarations into the tree a fresh installation
// starts with. It is also the navigation when nothing stores menus.
func FromItems(items []*Item) []*Node {
	nodes := make([]*Node, 0, len(items))
	for _, item := range items {
		if item == nil {
			continue
		}
		node := &Node{Source: item.ModuleName, Sort: item.SortOrder}
		if item.Kind == Directory {
			node.Kind, node.PresetKey = Group, item.Alias
			node.Children = FromItems(item.ChildItems)
		} else {
			node.Kind, node.Route = Route, item.Alias
		}
		nodes = append(nodes, node)
	}
	return nodes
}
