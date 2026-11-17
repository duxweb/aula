# Homepage and HTTP responses

`HTTPServer()` and `Frontend()` enable Aula's default welcome page at `/`.
An application that serves the route registry itself can call `Welcome()`.
The page links to administration and the configured OpenAPI UI when enabled,
and shows an installation entry until setup is complete.

The welcome route is an exact-root fallback: it does not turn unknown URLs
into successful welcome responses. It is public and excluded from permissions
and the Admin OpenAPI document.

## Module-owned homepage

Source modules register normal public web routes with `Kit.Web()`:

```go
func (Module) Register(_ context.Context, kit *aula.Kit) error {
    kit.Web().Get("/{$}", func(ctx *route.Context) error {
        return ctx.HTML("<h1>My website</h1>")
    }).Name("cms.home").SkipDoc().SkipAuth().SkipPermission()
    return nil
}
```

`/{$}` is the Go router's exact root pattern. Use it for a homepage that should
leave other URLs to their own routes. A CMS can instead register a normal
`/{page...}` route for its whole site. Normal routes take priority over the
welcome fallback, including after the router has already been built. Modules
do not edit core files or remove the welcome route by name.

`/admin` and `/api/admin` retain their own more specific routes. Source-module
removal and rebuilding restores the default homepage. Process plugins retain
their existing public-prefix restrictions.

## Content negotiation

The request's `Accept` header expresses the preferred response format. Runa
`Context.Negotiate` honors quality values, specific media ranges and `q=0`
exclusions, and adds `Vary: Accept`. See
[HTTP Accept semantics](https://www.rfc-editor.org/rfc/rfc9110.html#name-accept).

The default behavior is:

| Response | Behavior |
| --- | --- |
| Welcome page | HTML by default; JSON with `Accept: application/json` |
| Errors | HTML, JSON, XML or text according to `Accept`; JSON by default |
| Explicit `ctx.JSON(...)` | JSON, including when opened from a browser |
| Explicit HTML/template route | HTML |
| Downloads and SSE | Their explicit content type and streaming behavior |

This follows the Dux distinction between web pages and API data. Browser
navigation is not a request to transform arbitrary successful API data into
an HTML page.

A module can offer different successful representations explicitly:

```go
switch ctx.Negotiate("text/html", "application/json") {
case "text/html":
    return ctx.HTML("<h1>Application ready</h1>")
case "application/json":
    return ctx.JSON(map[string]bool{"ready": true})
default:
    return ctx.Error(http.StatusNotAcceptable, "Unsupported response format")
}
```

`Content-Type` describes the body being sent; `Accept` describes the response
the caller prefers. Client integrations should send `Accept: application/json`
for API responses. Route/group-specific error renderers can override the
application default.
