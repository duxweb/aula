package assets

import (
	"io"
	"testing"
	"testing/fstest"
)

func TestOpenValidatesAndReadsModuleAssets(t *testing.T) {
	registry := NewRegistry()
	if err := registry.Register("system", fstest.MapFS{"pages/users.json": {Data: []byte(`{"type":"page"}`)}}); err != nil {
		t.Fatal(err)
	}

	file, err := registry.Open("system", "pages/users.json")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	content, err := io.ReadAll(file)
	if err != nil {
		t.Fatal(err)
	}
	if string(content) != `{"type":"page"}` {
		t.Fatalf("asset content = %q", content)
	}
	if _, err := registry.Open("system", "../secret"); err == nil {
		t.Fatal("Open accepted a path traversal")
	}
}

func TestRegisterRejectsDuplicateModule(t *testing.T) {
	registry := NewRegistry()
	filesystem := fstest.MapFS{}
	if err := registry.Register("system", filesystem); err != nil {
		t.Fatal(err)
	}
	if err := registry.Register("system", filesystem); err == nil {
		t.Fatal("Register accepted a duplicate module")
	}
}

func TestLocalesMergeNamespacedMessages(t *testing.T) {
	registry := NewRegistry()
	if err := registry.Register("system", fstest.MapFS{
		"locales/en.json":    {Data: []byte(`{"system.users":"Users"}`)},
		"locales/zh-CN.json": {Data: []byte(`{"system.users":"Users"}`)},
	}); err != nil {
		t.Fatal(err)
	}
	if err := registry.Register("install", fstest.MapFS{
		"locales/en.json": {Data: []byte(`{"install.title":"Installation"}`)},
	}); err != nil {
		t.Fatal(err)
	}
	if got := registry.Locales(); len(got) != 2 || got[0] != "en" || got[1] != "zh-CN" {
		t.Fatalf("locale list = %v", got)
	}
	messages, err := registry.Messages("en")
	if err != nil {
		t.Fatal(err)
	}
	if messages["system.users"] != "Users" || messages["install.title"] != "Installation" {
		t.Fatalf("merged messages = %#v", messages)
	}
}

func TestMessagesSkipsModulesWithoutRequestedLocale(t *testing.T) {
	registry := NewRegistry()
	if err := registry.Register("install", fstest.MapFS{
		"locales/en-US.json": {Data: []byte(`{"install.title":"Installation"}`)},
	}); err != nil {
		t.Fatal(err)
	}
	if err := registry.Register("system", fstest.MapFS{
		"locales/zh-CN.json": {Data: []byte(`{"system.title":"System"}`)},
	}); err != nil {
		t.Fatal(err)
	}

	messages, err := registry.Messages("en-US")
	if err != nil {
		t.Fatal(err)
	}
	if messages["install.title"] != "Installation" || len(messages) != 1 {
		t.Fatalf("English messages = %#v", messages)
	}
}
