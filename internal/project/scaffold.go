package project

import (
	"context"
	"fmt"
	"go/format"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Generate creates and registers a module in the project's own app directory.
func (p *Project) Generate(ctx context.Context, name string) error {
	if !NamePattern.MatchString(name) {
		return fmt.Errorf("aula: module names must match %s", NamePattern)
	}
	importPath, err := p.ModulePath()
	if err != nil {
		return err
	}
	modules, err := p.Modules()
	if err != nil {
		return err
	}
	for _, item := range modules {
		if item.Name == name {
			return fmt.Errorf("aula: module %s is already registered", name)
		}
	}
	target := filepath.Join(p.Root, "app", name)
	if _, err := os.Lstat(target); !os.IsNotExist(err) {
		return fmt.Errorf("aula: module directory %s already exists or cannot be inspected", target)
	}
	title := strings.ToUpper(name[:1]) + strings.ReplaceAll(name[1:], "_", " ")
	source := fmt.Sprintf(`package %s
import (
 "context"
 "github.com/duxweb/aula"
 "github.com/duxweb/aula/menu"
 %q
)
type Module struct{}
func(Module)Name()string{return %q}
func(Module)Pluggable()bool{return true}
func(Module)Register(_ context.Context,kit *aula.Kit)error{
 if err:=admin.Register(kit);err!=nil{return err}
 if err:=kit.Pages().Add(aula.PageRoute{Name:%q,Path:%q,Page:"pages/statuses.json",Title:%q,TitleKey:%q});err!=nil{return err}
 if err:=kit.Permissions().Resource(%q,%q,%q);err!=nil{return err}
 if err:=kit.Menus().Add(menu.Preset(%q));err!=nil{return err}
 return kit.Assets(assets)
}`, name, importPath+"/app/"+name+"/admin", name, name+".status.list", "/"+name, title, name+".title", name+".status", title, name+".title", name+".status.list")
	code, err := format.Source([]byte(source))
	if err != nil {
		return err
	}
	controller := fmt.Sprintf(`package admin
import (
 "github.com/duxweb/aula"
 "github.com/duxweb/runa/route"
)
func registerStatuses(kit *aula.Kit)error{
 kit.Admin().Get(%q,func(ctx *route.Context)error{return ctx.JSON(map[string]any{"data":map[string]string{"status":"ready"}})}).Name(%q).Summary(%q)
 return nil
}`, "/"+name+"/status", name+".status.list", title+" status")
	controllerCode, err := format.Source([]byte(controller))
	if err != nil {
		return err
	}
	files := map[string][]byte{
		"module.go":           code,
		"assets.go":           []byte("package " + name + "\n\nimport \"embed\"\n\n//go:embed all:pages all:locales\nvar assets embed.FS\n"),
		"admin/register.go":   []byte("package admin\n\nimport \"github.com/duxweb/aula\"\n\nfunc Register(kit *aula.Kit)error{return registerStatuses(kit)}\n"),
		"admin/statuses.go":   controllerCode,
		"pages/statuses.json": []byte(fmt.Sprintf(`{"root":"page","elements":{"page":{"type":"DashboardPage","props":{"title":{"$t":%q},"metrics":[{"key":"status","label":{"$t":%q},"value":{"$t":%q}}]},"children":[]}}}`+"\n", name+".title", name+".status", name+".ready")),
		"locales/en-US.json":  []byte(fmt.Sprintf("{%q:%q,%q:%q,%q:%q}\n", name+".title", title, name+".status", "Status", name+".ready", "Ready")),
	}
	for filename, data := range files {
		if err := WriteFile(filepath.Join(target, filename), data, fs.FileMode(0o644)); err != nil {
			os.RemoveAll(target)
			return err
		}
	}
	if err := p.change(func() error {
		return p.save(append(modules, Module{Name: name, Path: importPath + "/app/" + name, Local: true}))
	}); err != nil {
		os.RemoveAll(target)
		return err
	}
	return nil
}
