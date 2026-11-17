package menu

// Kind identifies the kind of an admin navigation item.
type Kind string

const (
	Directory  Kind = "directory"
	PageKind   Kind = "page"
	ModuleKind Kind = "module"
)

// Item is a declarative Lumi navigation entry.
type Item struct {
	Alias      string  `json:"alias"`
	Title      string  `json:"title"`
	TitleKey   string  `json:"title_key,omitempty"`
	Kind       Kind    `json:"type"`
	ModuleName string  `json:"module,omitempty"`
	IconName   string  `json:"icon,omitempty"`
	SortOrder  int     `json:"sort,omitempty"`
	RoutePath  string  `json:"path,omitempty"`
	PageSource string  `json:"page,omitempty"`
	HideMenu   bool    `json:"hidden,omitempty"`
	ChildItems []*Item `json:"children,omitempty"`
}

// Dir defines a directory menu item.
func Dir(alias, title string) *Item { return &Item{Alias: alias, Title: title, Kind: Directory} }

// Page defines a page menu item. Its alias is also its permission key when it
// exactly matches a registered backend route name; the page target is separate.
func Page(alias, title string) *Item { return &Item{Alias: alias, Title: title, Kind: PageKind} }

// Module defines a JavaScript module-backed page menu item.
func Module(alias, title string) *Item { return &Item{Alias: alias, Title: title, Kind: ModuleKind} }

func (item *Item) Icon(icon string) *Item {
	item.IconName = icon
	return item
}

// LabelKey sets the translation key for the menu label.
func (item *Item) LabelKey(key string) *Item {
	item.TitleKey = key
	return item
}

func (item *Item) Sort(sort int) *Item {
	item.SortOrder = sort
	return item
}

func (item *Item) Path(path string) *Item {
	item.RoutePath = path
	return item
}

func (item *Item) Page(path string) *Item {
	item.PageSource = path
	return item
}

// Module selects an ES module as the page source.
func (item *Item) Module(path string) *Item {
	item.Kind = ModuleKind
	item.PageSource = path
	return item
}

// Hidden keeps the page route available without displaying it in navigation.
func (item *Item) Hidden() *Item {
	item.HideMenu = true
	return item
}

func (item *Item) Children(children ...*Item) *Item {
	item.ChildItems = append(item.ChildItems, children...)
	return item
}

// Clone returns a deep copy of the menu item and its children.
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
