package aula

import runaopenapi "github.com/duxweb/runa/openapi"

// OpenAPIConfig builds the default OpenAPI 3.1 configuration for Aula admin routes.
// Pass it to runa/openapi.Provider when assembling a Runa application directly.
func OpenAPIConfig(options ...runaopenapi.Option) runaopenapi.Config {
	defaults := []runaopenapi.Option{
		runaopenapi.Title("Aula Admin API"),
		runaopenapi.JSON("/api/admin/openapi.json"),
		runaopenapi.UI("/api/admin/docs"),
	}
	return runaopenapi.Register("admin", append(defaults, options...)...)
}

// OpenAPI enables an OpenAPI 3.1 JSON document and Scalar UI for admin routes.
func (app *App) OpenAPI(options ...runaopenapi.Option) *App {
	if app.openAPISet {
		return app
	}
	app.openAPISet = true
	config := OpenAPIConfig(options...)
	app.docsURL = config.UIPath
	app.runa.Install(runaopenapi.Provider(config))
	return app
}
