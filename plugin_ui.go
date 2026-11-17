package aula

import (
	"embed"
	"io/fs"

	"github.com/duxweb/aula/menu"
)

//go:embed all:ui
var coreUI embed.FS

func (manager *pluginManager) registerUI() error {
	files, err := fs.Sub(coreUI, "ui")
	if err != nil {
		return err
	}
	if err := manager.app.kit.assets.Register("aula", files); err != nil {
		return err
	}
	item := menu.Page("aula.plugin.list", "Plugins").LabelKey("aula.plugins.title").Icon("blocks").Sort(950).Path("/plugins").Module("pages/plugins.js")
	item.ModuleName = "aula"
	return manager.app.kit.menus.Add(item)
}
