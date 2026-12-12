package assets

import (
	"encoding/json"
	"io"
	"strings"
	"testing"
)

func TestSharedPageElements(t *testing.T) {
	files := Snapshot{
		"pages/edit.json":      []byte(`{"root":"form","sharedElements":"level.elements","elements":{"form":{"type":"FormPage","children":["name"]}}}`),
		"pages/level.elements": []byte(`{"name":{"type":"FormField","props":{"value":{"$bindState":"/values/name"}}}}`),
	}
	registry := NewRegistry()
	if err := registry.Register("member", files); err != nil {
		t.Fatal(err)
	}
	file, err := registry.Open("member", "pages/edit.json")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	data, err := io.ReadAll(file)
	if err != nil {
		t.Fatal(err)
	}
	if !json.Valid(data) || strings.Contains(string(data), "sharedElements") || !strings.Contains(string(data), `"$bindState":"/values/name"`) {
		t.Fatalf("unexpected page: %s", data)
	}
	for _, name := range []string{"../bad.elements", "sub/bad.elements", "secrets.json", "missing.elements", "bad.elements", "duplicate.elements"} {
		files["pages/test.json"] = []byte(`{"sharedElements":"` + name + `","elements":{"form":{}}}`)
		files["pages/bad.elements"] = []byte("null")
		files["pages/duplicate.elements"] = []byte(`{"form":{}}`)
		if _, err := ReadPage(files, "pages/test.json"); err == nil {
			t.Errorf("accepted %q", name)
		}
	}
}
