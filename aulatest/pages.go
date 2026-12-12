package aulatest

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/duxweb/aula/assets"
)

// CheckPages checks JSON page contracts and runs lumi-check when Node is present.
// Node's absence skips only Catalog checking; static contract checks still run.
func CheckPages(t testing.TB, filesystem fs.FS, locales []string, options ...Options) {
	t.Helper()
	settings := Options{}
	if len(options) > 0 {
		settings = options[0]
	}
	for _, issue := range InspectPages(filesystem, locales, settings) {
		t.Error(issue.String())
	}
	for _, issue := range catalogIssues(t, filesystem, settings.Catalog) {
		t.Error(issue.String())
	}
}

// InspectPages runs filesystem, translation and API association checks without Node.
func InspectPages(filesystem fs.FS, locales []string, options Options) []Issue {
	var issues []Issue
	add := func(code, file, location, message string) {
		issues = append(issues, Issue{Code: code, File: file, Path: location, Message: message})
	}
	if len(locales) == 0 {
		entries, _ := fs.ReadDir(filesystem, "locales")
		for _, entry := range entries {
			if !entry.IsDir() && strings.HasSuffix(entry.Name(), ".json") {
				locales = append(locales, strings.TrimSuffix(entry.Name(), ".json"))
			}
		}
	}
	messages := map[string]map[string]string{}
	for _, locale := range locales {
		name := "locales/" + locale + ".json"
		data, err := fs.ReadFile(filesystem, name)
		var table map[string]string
		if err == nil {
			err = json.Unmarshal(data, &table)
		}
		if err != nil {
			add("locale_file", name, "", err.Error())
			continue
		}
		messages[locale] = table
	}
	if len(messages) == 0 {
		add("locale_file", "locales", "", "A module needs at least one locale")
	}
	documents := map[string]map[string]any{}
	err := fs.WalkDir(filesystem, "pages", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || !strings.HasSuffix(name, ".json") {
			return nil
		}
		data, err := assets.ReadPage(filesystem, name)
		var document map[string]any
		if err == nil {
			err = json.Unmarshal(data, &document)
		}
		if err != nil {
			add("page_json", name, "", err.Error())
		} else {
			documents[name] = document
		}
		return nil
	})
	if err != nil {
		add("page_read", "pages", "", err.Error())
	}
	// A settings section's fragment ({state, elements, children}) is checked
	// as the page it becomes part of: its cards inside a plain container.
	if entries, err := fs.ReadDir(filesystem, "settings"); err == nil {
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
				continue
			}
			name := "settings/" + entry.Name()
			data, err := fs.ReadFile(filesystem, name)
			var fragment struct {
				State    map[string]any `json:"state"`
				Elements map[string]any `json:"elements"`
				Children []any          `json:"children"`
			}
			if err == nil {
				err = json.Unmarshal(data, &fragment)
			}
			if err != nil {
				add("page_json", name, "", err.Error())
				continue
			}
			if len(fragment.Children) == 0 {
				add("settings_section", name, "/children", "A settings section needs at least one card")
			}
			elements := map[string]any{"section": map[string]any{"type": "Stack", "props": map[string]any{}, "children": fragment.Children}}
			for id, element := range fragment.Elements {
				elements[id] = element
			}
			documents[name] = map[string]any{"root": "section", "state": fragment.State, "elements": elements}
		}
	}
	pageResources := map[string]string{}
	independent := []string{}
	if options.Kit != nil {
		for _, resource := range options.Kit.Resources() {
			if resource.Module != options.Module {
				continue
			}
			if resource.Page != "" {
				pageResources[resource.Page] = strings.TrimPrefix(resource.Path, "/")
				if _, ok := documents[resource.Page]; !ok {
					add("resource_page", resource.Page, "", "The registered resource page does not exist")
				}
			}
			for _, route := range resource.Routes {
				independent = append(independent, route.Path)
				pageResources[route.Source] = strings.TrimPrefix(resource.Path, "/")
				if _, ok := documents[route.Source]; !ok {
					add("resource_page", route.Source, "", "The registered independent page does not exist")
				}
			}
		}
		// Related-list navigation uses an existing list page. Standalone forms
		// still need an explicit Resource.Route; create/edit/upload pages do not
		// turn a small form into an independent-page exception.
		for _, page := range options.Kit.PageRegistry().List() {
			if strings.HasSuffix(page.Name, ".list") {
				independent = append(independent, page.Path)
			}
		}
	}
	for name, document := range documents {
		if expected, ok := pageResources[name]; ok && pageResource(document) != expected {
			add("resource_binding", name, "/elements", "The page resource differs from its Go registration: expected "+expected)
		}
		walkJSON(document["elements"], "/elements", func(value map[string]any, location string) {
			if key, ok := value["$t"].(string); ok {
				for locale, table := range messages {
					if _, exists := table[key]; !exists {
						add("locale_key", name, location, "Missing "+key+" in "+locale)
					}
				}
			}
			for _, field := range []string{"label", "title", "description", "help", "placeholder"} {
				if text, exists := value[field]; location != "/elements" && exists && !translated(text) {
					add("translated_text", name, location+"/"+field, "UI text must use a $t expression")
				}
			}
			kind, _ := value["type"].(string)
			props := object(value["props"])
			if kind == "FormPage" || kind == "SettingsForm" {
				key, _ := object(props["title"])["$t"].(string)
				if key == "" || strings.HasSuffix(key, ".create") || strings.HasSuffix(key, ".edit") {
					add("specific_title", name, location+"/props/title", "Give the form a specific translated title")
				}
			}
			if kind == "SettingsForm" && props["id"] == nil && props["initialValues"] == nil {
				add("settings_form_id", name, location+"/props/id", "SettingsForm must set props.id (e.g. \"default\") so it loads via GET /{resource}/{id} and saves via PUT /{resource}/{id}")
			}
			if kind == "SettingsForm" && strings.HasPrefix(name, "pages/") {
				if rootNode := pageRoot(document); rootNode == nil || rootNode["type"] != "SettingsPage" {
					add("settings_page_wrapper", name, location, "Standalone pages containing SettingsForm must use SettingsPage as their root element so Lumi settings layout and navigation apply")
				}
			}
			if kind == "ListPage" {
				slots := object(value["slots"])
				if rowActions, _ := slots["rowActions"].([]any); len(rowActions) > 0 && props["activeRow"] == nil {
					add("list_active_row", name, location+"/props/activeRow", "ListPage with rowActions must bind props.activeRow (e.g. {\"$bindState\": \"/list/row\"})")
				}
				if views, _ := props["views"].([]any); len(views) > 0 {
					for _, item := range views {
						if view := object(item); view != nil && view["name"] == "all" {
							add("list_duplicate_all", name, location+"/props/views", "ListPage renders a built-in 'All' view automatically; remove the duplicate view named 'all'")
							break
						}
					}
				}
				if filterFields, _ := props["filterFields"].([]any); len(filterFields) > 0 {
					searchField, _ := props["searchField"].(string)
					if searchField == "" {
						searchField = "keyword"
					}
					for _, item := range filterFields {
						ff := object(item)
						fieldName := ff["field"]
						if fieldName == nil {
							fieldName = ff["name"]
						}
						if ff != nil && ff["widget"] == "search" && (fieldName == "keyword" || fieldName == searchField) {
							add("list_duplicate_search", name, location+"/props/filterFields", "ListPage already renders a built-in search box; remove the duplicate search filter field")
							break
						}
					}
				}
			}
			if resource, ok := value["resource"].(string); ok && options.Kit != nil {
				target := "/api/admin/" + strings.Trim(resource, "/")
				if id, exists := value["id"]; exists {
					if object(id) != nil {
						target += "/__record__"
					} else {
						target += "/" + fmt.Sprint(id)
					}
				}
				if operation, _ := value["operation"].(string); operation == "custom" {
					if custom, ok := value["url"].(string); ok {
						target = "/api/admin/" + strings.Trim(custom, "/")
					}
				}
				found := false
				for _, route := range options.Kit.RouteRegistry().Routes() {
					if matchesPageRoute(route.FullPath, target) || strings.HasPrefix(route.FullPath, target+"/{") {
						found = true
						break
					}
				}
				if !found {
					add("resource_endpoint", name, location+"/resource", "No registered API handles resource "+resource)
				}
			}
			action, _ := value["action"].(string)
			params := object(value["params"])
			if action == "navigate" {
				target, _ := params["to"].(string)
				found := false
				for _, route := range independent {
					if matchesPageRoute(route, target) {
						found = true
					}
				}
				if !found {
					add("navigate_route", name, location+"/params/to", "Navigation must target an explicit Resource.Route page; use openDrawer for small forms")
				}
			}
			if action == "openDrawer" {
				if drawer, hasName := params["name"]; hasName {
					if _, hasSource := params["src"]; hasSource {
						add("drawer_source", name, location+"/params", "Use either a named drawer or a page source, not both")
						return
					}
					drawerName, ok := drawer.(string)
					source, declared := options.NamedDrawers[drawerName]
					if !ok || drawerName == "" || !declared {
						add("drawer_name", name, location+"/params/name", "Use a static, declared drawer name")
						return
					}
					if _, err := readPage(filesystem, source); err != nil {
						add("drawer_name", name, location+"/params/name", "The named drawer implementation does not exist or has an invalid path: "+source)
					}
					return
				}
				source, ok := params["src"].(string)
				if !ok {
					add("drawer_source", name, location+"/params/src", "Use a static, existing page source")
					return
				}
				targetFS, sourcePath := filesystem, source
				if strings.HasPrefix(source, "/admin/assets/") {
					parts := strings.SplitN(strings.TrimPrefix(source, "/admin/assets/"), "/", 2)
					if len(parts) != 2 || options.Module != "" && parts[0] != options.Module {
						if len(parts) == 2 && options.Kit != nil {
							targetFS, _ = options.Kit.AssetRegistry().FS(parts[0])
						} else {
							targetFS = nil
						}
					}
					if len(parts) == 2 {
						sourcePath = parts[1]
					}
				} else if options.Module != "" {
					add("drawer_source", name, location+"/params/src", "Drawer page source inside a module must use an absolute asset URL (/admin/assets/<module>/pages/...): "+source)
					return
				}
				data, err := readPage(targetFS, sourcePath)
				if err != nil {
					add("drawer_source", name, location+"/params/src", "The drawer page does not exist: "+source)
					return
				}
				var target map[string]any
				if json.Unmarshal(data, &target) == nil {
					inspectDrawerTarget(target, func(id string, node map[string]any, inEditForm bool) {
						props := object(node["props"])
						if node["type"] == "FormPage" && object(props["id"])["$state"] == "/$drawer/id" {
							add("drawer_id", name, location+"/params/src", "The edit page reads /$drawer/id; the host provides /drawer/id")
						}
						if node["type"] == "FormField" && inEditForm && props["value"] == nil && props["disabled"] != true && props["readOnly"] != true && props["fieldType"] != "custom" {
							children, _ := node["children"].([]any)
							if len(children) == 0 && len(object(node["slots"])) == 0 {
								add("form_binding", name, location+"/params/src", "The edit field "+id+" in "+source+" needs a value binding")
							}
						}
						multiline := node["type"] == "Textarea" || node["type"] == "FormField" && (props["widget"] == "Textarea" || props["widget"] == nil && props["fieldType"] == "text")
						if params["mode"] == "modal" && multiline {
							add("drawer_mode", name, location+"/params/mode", "Open the multiline field "+id+" in a drawer")
						}
					})
					if pageRoot(document)["type"] == "ListPage" {
						expected := pageResource(document)
						actual := pageResource(target)
						if expected != "" && actual != "" && expected != actual {
							add("drawer_resource", name, location+"/params/src", "The form and its list must use the same API resource")
						}
					}
				}
			}
		})
	}
	sort.Slice(issues, func(i, j int) bool { return issues[i].String() < issues[j].String() })
	return issues
}

func readPage(filesystem fs.FS, name string) ([]byte, error) {
	if filesystem == nil || !fs.ValidPath(name) {
		return nil, fs.ErrNotExist
	}
	return assets.ReadPage(filesystem, name)
}

func object(value any) map[string]any {
	result, _ := value.(map[string]any)
	return result
}

func pageRoot(document map[string]any) map[string]any {
	name, _ := document["root"].(string)
	return object(object(document["elements"])[name])
}

// Follow rendered descendants, including slots. Unused definitions and cyclic
// references must not turn a short form into a multiline form.
func inspectDrawerTarget(document map[string]any, visit func(string, map[string]any, bool)) {
	type element struct {
		id   string
		edit bool
	}
	elements := object(document["elements"])
	root, _ := document["root"].(string)
	pending := []element{{id: root}}
	seen := map[element]bool{}
	for len(pending) > 0 {
		current := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		if seen[current] {
			continue
		}
		seen[current] = true
		node := object(elements[current.id])
		if node == nil {
			continue
		}
		props := object(node["props"])
		if node["type"] == "FormPage" {
			current.edit = props["id"] != nil && props["valuesPath"] != nil
		}
		visit(current.id, node, current.edit)
		appendChildren := func(value any) {
			children, _ := value.([]any)
			for _, child := range children {
				if id, ok := child.(string); ok {
					pending = append(pending, element{id, current.edit})
				}
			}
		}
		appendChildren(node["children"])
		for _, slot := range object(node["slots"]) {
			appendChildren(slot)
		}
	}
}

// A Page may wrap its FormPage to keep a one-time result in the same layer.
func pageResource(document map[string]any) string {
	if resource, ok := object(pageRoot(document)["props"])["resource"].(string); ok {
		return resource
	}
	resources := map[string]bool{}
	for _, element := range object(document["elements"]) {
		node := object(element)
		if node["type"] == "FormPage" || node["type"] == "SettingsForm" {
			if resource, ok := object(node["props"])["resource"].(string); ok {
				resources[resource] = true
			}
		}
	}
	if len(resources) == 1 {
		for resource := range resources {
			return resource
		}
	}
	return ""
}

func translated(value any) bool {
	text := object(value)
	if key, ok := text["$t"].(string); ok && key != "" {
		return true
	}
	return false
}

func walkJSON(value any, location string, visit func(map[string]any, string)) {
	switch current := value.(type) {
	case map[string]any:
		visit(current, location)
		for key, child := range current {
			if key != "initialValues" {
				walkJSON(child, location+"/"+strings.ReplaceAll(strings.ReplaceAll(key, "~", "~0"), "/", "~1"), visit)
			}
		}
	case []any:
		for index, child := range current {
			walkJSON(child, fmt.Sprintf("%s/%d", location, index), visit)
		}
	}
}

func matchesPageRoute(pattern, target string) bool {
	parsed, err := url.Parse(target)
	if err != nil || parsed.IsAbs() || parsed.Host != "" || path.Clean(parsed.Path) != parsed.Path {
		return false
	}
	parts := strings.Split(pattern, "/")
	for index, part := range parts {
		if strings.HasPrefix(part, "{") && strings.HasSuffix(part, "}") {
			parts[index] = "[^/]+"
		} else {
			parts[index] = regexp.QuoteMeta(part)
		}
	}
	matched, _ := regexp.MatchString("^"+strings.Join(parts, "/")+"$", parsed.Path)
	return matched
}
