package aula

import runaopenapi "github.com/duxweb/runa/openapi"

// OpenAPI enables an OpenAPI 3.1 JSON document and Scalar UI for admin routes.
func (app *App) OpenAPI(options ...runaopenapi.Option) *App {
	if app.openAPISet {
		return app
	}
	app.openAPISet = true
	defaults := []runaopenapi.Option{
		runaopenapi.Title("Aula Admin API"),
		runaopenapi.JSON("/api/admin/openapi.json"),
		runaopenapi.UI("/api/admin/docs"),
	}
	config := runaopenapi.Register("admin", append(defaults, options...)...)
	app.docsURL = config.UIPath
	app.runa.Install(runaopenapi.Provider(config))
	return app
}
