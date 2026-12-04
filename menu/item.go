package menu

// Kind identifies the kind of a preset navigation declaration.
type Kind string

const (
	// Directory is a preset group: a module at the top level, a titled group below it.
	Directory Kind = "directory"
	// PresetKind places a registered page route in the default navigation.
	PresetKind Kind = "preset"
)

// Item declares where a module's pages sit in the navigation by default.
// Declarations seed the stored menu when a module is installed; afterwards
// administrators own the stored tree. Routes and their pages are registered
// separately, so a page stays reachable when no menu points at it.
type Item struct {
	// Alias names a directory, or is the page route name of a preset entry.
	Alias       string  `json:"alias"`
	Title       string  `json:"title,omitempty"`
	TitleKey    string  `json:"title_key,omitempty"`
	Kind        Kind    `json:"type"`
	ModuleName  string  `json:"module,omitempty"`
	IconName    string  `json:"icon,omitempty"`
	SortOrder   int     `json:"sort,omitempty"`
	ParentAlias string  `json:"parent,omitempty"`
	ChildItems  []*Item `json:"children,omitempty"`
}

// Dir declares a preset group.
func Dir(alias, title string) *Item { return &Item{Alias: alias, Title: title, Kind: Directory} }

// Preset places the page route named route in the default navigation. Its
// title and icon come from the page route.
func Preset(route string) *Item { return &Item{Alias: route, Kind: PresetKind} }

func (item *Item) Icon(icon string) *Item {
	item.IconName = icon
	return item
}

// LabelKey sets the translation key for a directory's title.
func (item *Item) LabelKey(key string) *Item {
	item.TitleKey = key
	return item
}

func (item *Item) Sort(sort int) *Item {
	item.SortOrder = sort
	return item
}

// Parent places the item in a registered directory at any depth.
func (item *Item) Parent(alias string) *Item {
	item.ParentAlias = alias
	return item
}

func (item *Item) Children(children ...*Item) *Item {
	item.ChildItems = append(item.ChildItems, children...)
	return item
}

// Clone returns a deep copy of the item and its children.
func (item *Item) Clone() *Item {
	if item == nil {
		return nil
	}
	clone := *item
	clone.ChildItems = make([]*Item, 0, len(item.ChildItems))
	for _, child := range item.ChildItems {
		clone.ChildItems = append(clone.ChildItems, child.Clone())
	}
	return &clone
}
