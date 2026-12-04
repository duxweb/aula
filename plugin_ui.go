package aula

import (
	"embed"
	"io/fs"
)

//go:embed all:ui
var coreUI embed.FS

// registerCoreUI serves Aula's shared translations such as the names of the
// standard resource actions.
func (kit *Kit) registerCoreUI() error {
	files, err := fs.Sub(coreUI, "ui")
	if err != nil {
		return err
	}
	return kit.assets.Register("aula", files)
}

