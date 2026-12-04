package aula

import (
	"html/template"
	"net/http"

	"github.com/duxweb/aula/setup"
	"github.com/duxweb/runa/route"
)

type welcomeData struct {
	Name       string `json:"name"`
	Status     string `json:"status"`
	AdminURL   string `json:"admin,omitempty"`
	DocsURL    string `json:"docs,omitempty"`
	InstallURL string `json:"install,omitempty"`
}

// installPageRoute is the route name a standalone installer registers.
const installPageRoute = "install.page"

// Welcome enables the default root page. Ordinary module routes, including
// CMS catch-all routes, always take priority. Frontend and HTTPServer enable it.
func (app *App) Welcome() *App {
	if app.welcomeSet {
		return app
	}
	app.welcomeSet = true
	app.kit.routes.Group("").SkipDoc().Get("/{$}", func(ctx *route.Context) error {
		docsURL := app.docsURL
		if docsURL == "" {
			for _, registered := range app.kit.routes.Routes() {
				if registered.Method == http.MethodGet && (registered.FullPath == "/api/admin/docs" || registered.FullPath == "/docs") {
					docsURL = registered.FullPath
					break
				}
			}
		}
		data := welcomeData{Name: "Aula", Status: string(setup.Ready), DocsURL: docsURL}
		if app.frontend != nil {
			data.Name, data.AdminURL = app.frontend.Title, "/admin"
		}
		if app.kit.setup != nil {
			state, err := app.kit.setup.State()
			if err != nil {
				return err
			}
			data.Status = string(state)
			if state != setup.Ready {
				for _, registered := range app.kit.routes.Routes() {
					if registered.RouteName == installPageRoute {
						data.InstallURL = registered.FullPath
						break
					}
				}
			}
		}
		ctx.Response().Header().Set("Cache-Control", "no-store")
		ctx.Response().Header().Set("X-Content-Type-Options", "nosniff")
		switch ctx.Negotiate("text/html", "application/json") {
		case "application/json":
			return ctx.JSON(map[string]any{"data": data})
		case "text/html":
			ctx.Response().Header().Set("Content-Type", "text/html; charset=utf-8")
			return welcomeTemplate.Execute(ctx.Response(), data)
		default:
			return ctx.Error(http.StatusNotAcceptable, "The welcome page supports HTML and JSON")
		}
	}).Name("aula.welcome").Summary("Default application welcome page").SkipAuth().SkipPermission().Fallback()
	return app
}

var welcomeTemplate = template.Must(template.New("welcome").Parse(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="color-scheme" content="light dark">
<title>{{.Name}}</title>
<style>
:root{--bg:#f5f5f5;--panel:#fafafa;--ink:#16161a;--soft:#52525b;--faint:#a1a1aa;--line:#e4e4e7;--accent:#16161a;--ok:#1f9d63;--grid:#16161a0d}
@media(prefers-color-scheme:dark){:root{--bg:#0d0d0f;--panel:#141417;--ink:#ededef;--soft:#a1a1aa;--faint:#64646d;--line:#26262b;--accent:#ededef;--ok:#3ccf8e;--grid:#ffffff0a}}
*{box-sizing:border-box}html,body{height:100%}
body{margin:0;background:var(--bg);color:var(--ink);font:15px/1.6 ui-sans-serif,system-ui,-apple-system,"Segoe UI","PingFang SC","Microsoft YaHei",sans-serif;-webkit-font-smoothing:antialiased}
body:before{content:"";position:fixed;inset:0;z-index:-1;pointer-events:none;background-image:linear-gradient(var(--grid) 1px,transparent 1px),linear-gradient(90deg,var(--grid) 1px,transparent 1px);background-size:56px 56px;-webkit-mask-image:radial-gradient(ellipse 80% 70% at 70% 30%,#000 30%,transparent 80%);mask-image:radial-gradient(ellipse 80% 70% at 70% 30%,#000 30%,transparent 80%)}
.page{min-height:100%;max-width:1120px;margin:0 auto;padding:28px clamp(20px,5vw,48px);display:flex;flex-direction:column}
header{display:flex;align-items:center;justify-content:space-between;gap:16px}
.brand{display:flex;align-items:center;gap:10px;font-weight:600;letter-spacing:-.01em}
.state{display:inline-flex;align-items:center;gap:8px;font-size:13px;color:var(--soft);padding:5px 12px 5px 10px;border:1px solid var(--line);border-radius:99px;background:var(--panel)}
.dot{width:7px;height:7px;border-radius:50%;background:var(--accent);box-shadow:0 0 0 3px color-mix(in srgb,var(--accent) 22%,transparent)}
.ready .dot{background:var(--ok);box-shadow:0 0 0 3px color-mix(in srgb,var(--ok) 22%,transparent)}
main{flex:1;display:flex;flex-direction:column;justify-content:center;padding:clamp(56px,10vh,120px) 0 48px}
.kicker{margin:0 0 20px;font:500 12px/1 ui-monospace,SFMono-Regular,Menlo,monospace;letter-spacing:.14em;text-transform:uppercase;color:var(--faint)}
.kicker b{color:var(--accent);font-weight:500}
h1{margin:0;max-width:14ch;font-size:clamp(44px,8.4vw,104px);line-height:.98;font-weight:650;letter-spacing:-.045em;overflow-wrap:anywhere}
.lede{margin:28px 0 0;max-width:520px;font-size:clamp(16px,1.6vw,18px);color:var(--soft)}
nav{display:flex;flex-wrap:wrap;gap:12px;margin-top:40px}
a.btn{display:inline-flex;align-items:center;gap:10px;height:46px;padding:0 20px;border-radius:12px;font-size:15px;font-weight:550;text-decoration:none;color:var(--ink);border:1px solid var(--line);background:var(--panel);transition:transform .15s,border-color .15s,background .15s}
a.btn:hover{border-color:var(--faint)}
a.btn.primary{background:var(--ink);color:var(--bg);border-color:var(--ink)}
a.btn.primary:hover{transform:translateY(-1px)}
a.btn svg{width:16px;height:16px;transition:transform .15s}a.btn.primary:hover svg{transform:translateX(3px)}
a.btn:focus-visible{outline:2px solid var(--accent);outline-offset:3px}
ol{list-style:none;margin:0;padding:0;display:grid;grid-template-columns:repeat(3,1fr);border-top:1px solid var(--line)}
li{padding:20px 20px 4px 0;position:relative}
li:before{content:"";position:absolute;top:-1px;left:0;height:2px;width:0;background:var(--ink)}
li.done:before{width:100%}li.now:before{width:40%;background:var(--accent)}
.num{font:500 12px/1 ui-monospace,SFMono-Regular,Menlo,monospace;color:var(--faint)}
.title{display:block;margin-top:10px;font-weight:600}
.hint{display:block;font-size:13px;color:var(--faint)}
li.done .hint{color:var(--ok)}li.now .hint{color:var(--accent)}
footer{display:flex;justify-content:space-between;gap:16px;padding-top:28px;margin-top:40px;font-size:12px;color:var(--faint)}
footer a{color:inherit}
@media(max-width:640px){ol{grid-template-columns:1fr}li{padding:14px 0;border-bottom:1px solid var(--line)}li:before{display:none}}
@media(prefers-reduced-motion:reduce){*{transition:none!important}}
</style>
</head>
<body class="{{.Status}}">
{{- $ready := eq .Status "ready"}}{{$installing := eq .Status "installing"}}
<div class="page">
<header>
<span class="brand">{{.Name}}</span>
<span class="state" role="status"><span class="dot"></span>{{if $ready}}System ready{{else}}Installation required{{end}}</span>
</header>
<main>
<p class="kicker"><b>●</b> {{if $ready}}Welcome{{else}}Welcome · Setup pending{{end}}</p>
<h1>{{.Name}}</h1>
{{if $ready}}<p class="lede">Your application is up and running. Head to the administration panel to manage content, users and settings.</p>
{{else}}<p class="lede">Your project is ready for setup. Connect a database and create the first administrator — it takes about a minute.</p>{{end}}
<nav aria-label="Application links">
{{- if and (not $ready) .InstallURL}}<a class="btn primary" href="{{.InstallURL}}">Continue installation<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.6" aria-hidden="true"><path d="M3 8h10M9 4l4 4-4 4"/></svg></a>
{{- else if .AdminURL}}<a class="btn primary" href="{{.AdminURL}}">{{if $ready}}Open administration{{else}}Continue installation{{end}}<svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.6" aria-hidden="true"><path d="M3 8h10M9 4l4 4-4 4"/></svg></a>{{end}}
{{- if .DocsURL}}<a class="btn" href="{{.DocsURL}}">API documentation</a>{{end}}
</nav>
</main>
<ol aria-label="Setup progress">
<li class="{{if or $installing $ready}}done{{else}}now{{end}}"><span class="num">01</span><span class="title">Database</span><span class="hint">{{if or $installing $ready}}Connected{{else}}Next step{{end}}</span></li>
<li class="{{if $ready}}done{{else if $installing}}now{{end}}"><span class="num">02</span><span class="title">Administrator</span><span class="hint">{{if $ready}}Created{{else if $installing}}Next step{{else}}Waiting{{end}}</span></li>
<li class="{{if $ready}}done{{end}}"><span class="num">03</span><span class="title">Launch</span><span class="hint">{{if $ready}}Live{{else}}Waiting{{end}}</span></li>
</ol>
<footer><span>Powered by Aula</span>{{if .DocsURL}}<a href="{{.DocsURL}}">API reference</a>{{end}}</footer>
</div>
</body>
</html>`))
