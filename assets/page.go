package assets

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"path"
	"strings"
)

// ReadPage returns a native Lumi Spec. A page can name one sibling
// "*.elements" file containing a JSON object of shared element IDs and nodes.
// Local elements and the shared file must have disjoint IDs. Fragments cannot
// reference other files, and state, actions and bindings stay on the page.
func ReadPage(filesystem fs.FS, name string) ([]byte, error) {
	data, err := fs.ReadFile(filesystem, name)
	if err != nil || !strings.HasSuffix(name, ".json") || !bytes.Contains(data, []byte(`"sharedElements"`)) {
		return data, err
	}
	var page map[string]json.RawMessage
	if err := json.Unmarshal(data, &page); err != nil {
		return nil, err
	}
	reference, ok := page["sharedElements"]
	if !ok {
		return data, nil
	}
	var sibling string
	if json.Unmarshal(reference, &sibling) != nil || !fs.ValidPath(sibling) || strings.ContainsAny(sibling, `/\:`) || !strings.HasSuffix(sibling, ".elements") {
		return nil, fmt.Errorf("assets: %s needs a sibling .elements file", name)
	}
	shared, err := fs.ReadFile(filesystem, path.Join(path.Dir(name), sibling))
	if err != nil {
		return nil, err
	}
	var fields, local map[string]json.RawMessage
	if json.Unmarshal(shared, &fields) != nil || len(fields) == 0 {
		return nil, fmt.Errorf("assets: %s needs a non-empty object of shared elements", sibling)
	}
	if json.Unmarshal(page["elements"], &local) != nil || local == nil {
		return nil, fmt.Errorf("assets: %s needs an elements object", name)
	}
	for id, node := range fields {
		if _, exists := local[id]; exists {
			return nil, fmt.Errorf("assets: duplicate element %q in %s and %s", id, name, sibling)
		}
		local[id] = node
	}
	delete(page, "sharedElements")
	page["elements"], err = json.Marshal(local)
	if err != nil {
		return nil, err
	}
	return json.Marshal(page)
}
