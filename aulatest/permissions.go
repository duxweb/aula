package aulatest

import (
	"encoding/json"
	"io/fs"
	"sort"
	"strings"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula/menu"
)

// InspectPermissions checks that every permission a module's routes define
// can be read in a role editor, in every locale, and that its preset menu
// points at pages that exist. filesystem holds the module's locale files.
func InspectPermissions(filesystem fs.FS, locales []string, options Options) []Issue {
	var issues []Issue
	if options.Kit == nil || options.Module == "" {
		return issues
	}
	add := func(code, file, message string) {
		issues = append(issues, Issue{Code: code, File: file, Message: message})
	}
	if len(locales) == 0 {
		entries, _ := fs.ReadDir(filesystem, "locales")
		for _, entry := range entries {
			if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".json") {
				locales = append(locales, strings.TrimSuffix(entry.Name(), ".json"))
			}
		}
	}
	tables := map[string]map[string]string{}
	for _, locale := range locales {
		name := "locales/" + locale + ".json"
		data, err := fs.ReadFile(filesystem, name)
		var table map[string]string
		if err != nil || json.Unmarshal(data, &table) != nil {
			// CheckPages reports unreadable locale files.
			continue
		}
		tables[locale] = table
		if options.Module != "aula" {
			for key := range table {
				if strings.HasPrefix(key, "aula.") {
					add("locale_reserved", name, "Keys starting with aula. belong to Aula; "+key+" must use the module prefix")
				}
			}
		}
	}
	translated := func(code, subject, key string) {
		if key == "" {
			add(code, subject, "Declare a translation key")
			return
		}
		for locale, table := range tables {
			if table[key] == "" {
				add(code, subject, "Missing "+key+" in "+locale)
			}
		}
	}
	resources := map[string]aula.PermissionResource{}
	for _, resource := range options.Kit.Permissions().Resources() {
		resources[resource.Name] = resource
		if resource.Module == options.Module {
			translated("resource_label", resource.Name, resource.LabelKey)
		}
	}
	missing := map[string]bool{}
	for _, permission := range options.Kit.Permissions().List() {
		if permission.Module != options.Module {
			continue
		}
		if !strings.HasPrefix(permission.Name, options.Module+".") {
			add("permission_name", permission.Name, "A permissioned route name starts with its module: "+options.Module+".<resource>.<action>")
		}
		if _, declared := resources[permission.Resource]; !declared && !missing[permission.Resource] {
			missing[permission.Resource] = true
			add("resource_undeclared", permission.Resource, "Declare the resource with aula.Resource(...).Label or kit.Permissions().Resource")
		}
		switch {
		case permission.LabelKey != "":
			translated("action_label", permission.Name, permission.LabelKey)
		case !aula.StandardAction(permission.Action):
			add("action_label", permission.Name, "A custom action declares its text with .Meta(\"labelKey\", \""+options.Module+".action."+permission.Action+"\")")
		}
	}
	var walk func([]*menu.Item)
	walk = func(items []*menu.Item) {
		for _, item := range items {
			if item.ModuleName == options.Module {
				if item.Kind == menu.Directory {
					translated("group_label", item.Alias, item.TitleKey)
				} else if _, registered := options.Kit.PageRegistry().Get(item.Alias); !registered {
					add("preset_route", item.Alias, "A preset menu names a registered page route")
				}
			}
			walk(item.ChildItems)
		}
	}
	walk(options.Kit.MenuRegistry().Items())
	for _, page := range options.Kit.PageRegistry().List() {
		if page.Owner == options.Module && page.TitleKey != "" {
			translated("page_title", page.Name, page.TitleKey)
		}
	}
	sort.Slice(issues, func(i, j int) bool { return issues[i].String() < issues[j].String() })
	return issues
}
