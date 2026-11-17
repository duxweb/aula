package aula

import "embed"

//go:generate bash scripts/update-base.sh

//go:embed all:base
var lumiBaseAssets embed.FS
