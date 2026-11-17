package sampleunsafe

import (
	"context"

	"github.com/duxweb/aula"
	"github.com/duxweb/oro"
)

type Module struct{}

func (Module) Name() string                                    { return "sample" }
func (Module) Pluggable() bool                                 { return true }
func (Module) Register(_ context.Context, kit *aula.Kit) error { return kit.Models(record{}) }

type record struct {
	oro.Model
	Value string
}

func (record) Define(schema *oro.SchemaBuilder) {
	schema.Table("sample_records")
	schema.Field("Value").String().Size(1)
}
