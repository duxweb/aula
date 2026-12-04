package sample

import (
	"context"
	"embed"
	"fmt"

	"github.com/duxweb/aula"
	"github.com/duxweb/aula/menu"
	"github.com/duxweb/oro"
	"github.com/duxweb/runa/ai/tool"
	"github.com/duxweb/runa/event"
	"github.com/duxweb/runa/route"
	"github.com/duxweb/runa/scope"
	"github.com/duxweb/runa/storage"
)

//go:embed all:pages all:locales
var files embed.FS

type Module struct{}

func (Module) Name() string    { return "sample" }
func (Module) Pluggable() bool { return true }

type record struct {
	oro.Model
	Value        string
	OwnerID      uint64
	DepartmentID uint64
}

func (record) Define(schema *oro.SchemaBuilder) {
	schema.Table("sample_records")
	schema.Field("Value").String().Size(128)
	schema.Field("OwnerID").UnsignedBigInt()
	schema.Field("DepartmentID").UnsignedBigInt()
}

func (Module) Register(_ context.Context, kit *aula.Kit) error {
	if err := kit.Models(record{}); err != nil {
		return err
	}
	if err := kit.DeclareDataScope("sample.records", aula.DataScopeFields{Owner: "OwnerID", Department: "DepartmentID"}); err != nil {
		return err
	}
	if err := kit.AddModelReportDataset[record](aula.ReportDataset{
		Key: "sample.records", Label: "Sample records", Permission: "sample.echo", DataScopeResource: "sample.records",
		Fields: []aula.ReportField{aula.ReportDimension("value", "Value", "Value", "string")},
	}); err != nil {
		return err
	}
	if err := kit.Seed(func(ctx context.Context, db *oro.DB) error {
		for _, row := range []record{{Value: "seeded", OwnerID: 1, DepartmentID: 10}, {Value: "private", OwnerID: 2, DepartmentID: 20}} {
			if _, err := db.Use[record]().Create(ctx, &row); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return err
	}
	kit.Admin().Get("/sample/echo", func(ctx *route.Context) error {
		prefix, err := aula.Request(ctx.Context(), kit, aula.RequestOf[string, string]("host.prefix"), "value")
		if err != nil {
			return err
		}
		return ctx.JSON(map[string]any{"data": map[string]string{"value": prefix}})
	}).Name("sample.echo")
	kit.Admin().Get("/sample/stream", func(ctx *route.Context) error {
		ctx.Response().Header().Set("Content-Type", "text/event-stream")
		if _, err := fmt.Fprint(ctx.Response(), "data: first\n\n"); err != nil {
			return err
		}
		if flusher, ok := ctx.Response().(interface{ Flush() }); ok {
			flusher.Flush()
		}
		_, err := fmt.Fprint(ctx.Response(), "data: second\n\n")
		return err
	}).Name("sample.stream")
	kit.Admin().Get("/sample/services", func(ctx *route.Context) error {
		disk, err := kit.Storage().Of(storage.DiskPrivate)
		if err != nil {
			return err
		}
		if err := disk.PutString(ctx.Context(), "sample/value.txt", "stored by plugin"); err != nil {
			return err
		}
		value, err := disk.GetString(ctx.Context(), "sample/value.txt")
		if err != nil {
			return err
		}
		pool, err := kit.Cache().Of[string]("default")
		if err != nil {
			return err
		}
		if err := pool.Set(ctx.Context(), "sample:value", value, 0); err != nil {
			return err
		}
		cached, _, err := pool.Get(ctx.Context(), "sample:value")
		if err != nil {
			return err
		}
		kit.Logger().InfoContext(ctx.Context(), "Plugin storage and cache verified", "sample", true)
		return ctx.JSON(map[string]any{"data": map[string]any{"value": cached, "config": kit.Config().Get[string]("sample_config"), "scope": scope.FromContext(ctx.Context()).Get("sample_custom")}})
	}).Name("sample.services")
	kit.RouteRegistry().RouteGroup().Get("/sample/public", func(ctx *route.Context) error {
		return ctx.JSON(map[string]any{"data": "public plugin route"})
	}).Name("sample.public").SkipAuth().SkipPermission()
	for _, name := range []string{"first", "second"} {
		kit.Events().On("sample.collect", func(_ context.Context, item *event.EventOf[*[]string]) error {
			*item.Payload = append(*item.Payload, name)
			return nil
		}, event.ListenerName(name))
	}
	if err := aula.Handle(kit, aula.RequestOf[string, string]("sample.greet"), func(_ context.Context, input string) (string, error) {
		return "hello " + input, nil
	}, event.ListenerName("greet")); err != nil {
		return err
	}
	if err := kit.Tools().Register(tool.Define[struct {
		Name string `json:"name"`
	}, string]{
		Name: "sample.greet", Description: "Greet a reader", Permission: "sample.echo", Handler: func(_ context.Context, input struct {
			Name string `json:"name"`
		}) (string, error) {
			return "hello " + input.Name, nil
		},
	}); err != nil {
		return err
	}
	if err := kit.Pages().Add(aula.PageRoute{Name: "sample.echo", Path: "/sample", Page: "pages/index.json", Title: "Sample"}); err != nil {
		return err
	}
	if err := kit.Permissions().Resource("sample.echo", "Sample", "sample.title"); err != nil {
		return err
	}
	if err := kit.Menus().Add(menu.Preset("sample.echo")); err != nil {
		return err
	}
	return kit.Assets(files)
}
