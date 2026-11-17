package menu

// Override stores an administrator's changes to a code-defined menu item.
type Override struct {
	Alias  string  `json:"alias"`
	Title  *string `json:"title,omitempty"`
	Icon   *string `json:"icon,omitempty"`
	Sort   *int    `json:"sort,omitempty"`
	Hidden *bool   `json:"hidden,omitempty"`
}

// ApplyOverrides returns a copy of the menu tree with saved changes applied.
func ApplyOverrides(items []*Item, overrides []Override) []*Item {
	byAlias := make(map[string]Override, len(overrides))
	for _, override := range overrides {
		byAlias[override.Alias] = override
	}
	var apply func([]*Item) []*Item
	apply = func(items []*Item) []*Item {
		result := make([]*Item, 0, len(items))
		for _, source := range items {
			if source == nil {
				continue
			}
			item := source.Clone()
			if override, ok := byAlias[item.Alias]; ok {
				if override.Title != nil {
					item.Title = *override.Title
					item.TitleKey = ""
				}
				if override.Icon != nil {
					item.IconName = *override.Icon
				}
				if override.Sort != nil {
					item.SortOrder = *override.Sort
				}
				if override.Hidden != nil {
					item.HideMenu = *override.Hidden
				}
			}
			item.ChildItems = apply(item.ChildItems)
			if item.Kind == Directory && len(item.ChildItems) == 0 {
				continue
			}
			result = append(result, item)
		}
		sortItems(result)
		return result
	}
	return apply(items)
}
