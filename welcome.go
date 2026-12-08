package aula

import (
	"html/template"
	"net/http"
	"strings"

	"github.com/duxweb/aula/setup"
	"github.com/duxweb/runa/route"
)

type welcomeData struct {
	Name       string            `json:"name"`
	Status     string            `json:"status"`
	AdminURL   string            `json:"admin,omitempty"`
	DocsURL    string            `json:"docs,omitempty"`
	InstallURL string            `json:"install,omitempty"`
	Locale     string            `json:"-"`
	HasAccept  bool              `json:"-"`
	Text       map[string]string `json:"-"`
}

var welcomeMessages = map[string]map[string]string{
	"en-US": {
		"langLabel":       "Language",
		"themeToggle":     "Toggle color theme",
		"ledeReady":       "Your modular Go application is live. Open the administration panel to manage content, modules, and settings, or browse the OpenAPI reference.",
		"ledeSetup":       "Your project is ready for setup. Connect a database and create the first administrator account — it takes about a minute.",
		"actionAdmin":     "Open administration",
		"actionInstall":   "Continue installation",
		"actionDocs":      "API documentation",
		"step1Title":      "Database",
		"step1Desc":       "SQLite, MySQL, or PostgreSQL storage",
		"step2Title":      "Administrator",
		"step2Desc":       "Owner account and permissions",
		"step3Title":      "Launch",
		"step3Desc":       "HTTP server, queue, and OpenAPI",
		"statusConnected": "Connected",
		"statusCreated":   "Created",
		"statusLive":      "Live",
		"statusNext":      "Next step",
		"statusWaiting":   "Waiting",
		"footerPowered":   "Powered by Aula",
		"footerDocs":      "OpenAPI Reference",
		"ariaNav":         "Application links",
		"ariaProgress":    "Setup progress",
	},
	"zh-CN": {
		"langLabel":       "选择语言",
		"themeToggle":     "切换深浅色主题",
		"ledeReady":       "模块化 Go 应用平台已就绪。前往管理后台配置内容、扩展模块与系统服务，或直接查阅 OpenAPI 接口文档。",
		"ledeSetup":       "项目已准备就绪。连接数据库并创建首个管理员账号，约一分钟即可完成初始化。",
		"actionAdmin":     "进入管理后台",
		"actionInstall":   "继续初始化安装",
		"actionDocs":      "API 接口文档",
		"step1Title":      "数据库",
		"step1Desc":       "SQLite / MySQL / PostgreSQL 存储",
		"step2Title":      "管理员",
		"step2Desc":       "超级管理员账号与权限",
		"step3Title":      "启动就绪",
		"step3Desc":       "HTTP 服务、队列与 OpenAPI",
		"statusConnected": "已连接",
		"statusCreated":   "已创建",
		"statusLive":      "运行中",
		"statusNext":      "下一步",
		"statusWaiting":   "待完成",
		"footerPowered":   "Powered by Aula",
		"footerDocs":      "OpenAPI 文档",
		"ariaNav":         "应用入口",
		"ariaProgress":    "初始化进度",
	},
}

func detectWelcomeLocale(r *http.Request) (locale string, explicit bool) {
	accept := strings.TrimSpace(r.Header.Get("Accept-Language"))
	if accept == "" {
		return "en-US", false
	}
	for _, part := range strings.Split(accept, ",") {
		tag := strings.ToLower(strings.TrimSpace(strings.SplitN(part, ";", 2)[0]))
		if tag == "" || tag == "*" {
			continue
		}
		if strings.HasPrefix(tag, "zh") {
			return "zh-CN", true
		}
		if strings.HasPrefix(tag, "en") {
			return "en-US", true
		}
	}
	return "en-US", false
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
		locale, explicit := detectWelcomeLocale(ctx.Request())
		data := welcomeData{
			Name:      "Aula",
			Status:    string(setup.Ready),
			DocsURL:   docsURL,
			Locale:    locale,
			HasAccept: explicit,
			Text:      welcomeMessages[locale],
		}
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
<html lang="{{.Locale}}" data-theme="light">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta name="color-scheme" content="light dark">
<title>{{.Name}}</title>
<script>
(()=>{try{const s=localStorage.getItem('aula.theme');const d=s==='dark'||(s!=='light'&&matchMedia('(prefers-color-scheme:dark)').matches);document.documentElement.setAttribute('data-theme',d?'dark':'light')}catch{}})()
</script>
<style>
:root,[data-theme="light"]{
  --bg:#FAFAFA;
  --bg-glow:radial-gradient(ellipse 80% 48% at 50% -12%,rgba(15,23,42,.045),transparent 72%);
  --grid:rgba(15,23,42,.042);
  --surface:#FFFFFF;
  --surface-subtle:#F4F5F7;
  --surface-hover:#F8FAFC;
  --ink:#0F172A;
  --ink-2:#475569;
  --ink-3:#64748B;
  --border:rgba(15,23,42,.085);
  --border-strong:rgba(15,23,42,.16);
  --shadow-card:0 1px 2px rgba(15,23,42,.04),0 14px 34px -14px rgba(15,23,42,.08),0 32px 64px -28px rgba(15,23,42,.06);
  --shadow-sm:0 1px 2px rgba(15,23,42,.05);
  --ok:#10B981;
  --ok-text:#059669;
  --ok-soft:rgba(16,185,129,.12);
  --focus:#2563EB;
  --focus-ring:rgba(37,99,235,.16);
  --btn-bg:#0F172A;
  --btn-fg:#FFFFFF;
  --btn-hover:#1E293B;
  --pill:rgba(255,255,255,.84);
}
[data-theme="dark"]{
  --bg:#090A0D;
  --bg-glow:radial-gradient(ellipse 75% 45% at 50% -14%,rgba(255,255,255,.055),transparent 72%);
  --grid:rgba(255,255,255,.036);
  --surface:#111318;
  --surface-subtle:#181B22;
  --surface-hover:#1A1E26;
  --ink:#F8FAFC;
  --ink-2:#94A3B8;
  --ink-3:#7E8B9F;
  --border:rgba(255,255,255,.085);
  --border-strong:rgba(255,255,255,.16);
  --shadow-card:0 1px 0 rgba(255,255,255,.04) inset,0 24px 64px -24px rgba(0,0,0,.72);
  --shadow-sm:0 1px 2px rgba(0,0,0,.35);
  --ok:#34D399;
  --ok-text:#34D399;
  --ok-soft:rgba(52,211,153,.14);
  --focus:#60A5FA;
  --focus-ring:rgba(96,165,250,.22);
  --btn-bg:#F8FAFC;
  --btn-fg:#090A0D;
  --btn-hover:#E2E8F0;
  --pill:rgba(17,19,24,.84);
}
*,*::before,*::after{box-sizing:border-box}
html,body{height:100%;margin:0}
body{
  background:var(--bg);
  color:var(--ink);
  font:14px/1.6 -apple-system,BlinkMacSystemFont,"SF Pro Display","PingFang SC","Hiragino Sans GB","Microsoft YaHei","Segoe UI",sans-serif;
  -webkit-font-smoothing:antialiased;
  -moz-osx-font-smoothing:grayscale;
  caret-color:var(--focus);
}
::selection{background:color-mix(in srgb,var(--focus) 20%,transparent);color:var(--ink)}
.mono{font-family:ui-monospace,"SF Mono",SFMono-Regular,Menlo,Consolas,monospace;font-variant-numeric:tabular-nums}
.backdrop{position:fixed;inset:0;pointer-events:none;z-index:0;background-image:var(--bg-glow)}
.backdrop::after{
  content:"";position:absolute;inset:0;
  background-image:linear-gradient(to right,var(--grid) 1px,transparent 1px),linear-gradient(to bottom,var(--grid) 1px,transparent 1px);
  background-size:48px 48px;
  -webkit-mask-image:radial-gradient(ellipse 74% 62% at 50% 24%,#000 18%,transparent 82%);
  mask-image:radial-gradient(ellipse 74% 62% at 50% 24%,#000 18%,transparent 82%);
}
.page{position:relative;z-index:1;min-height:100%;max-width:1060px;margin:0 auto;padding:24px clamp(20px,5vw,40px) 28px;display:flex;flex-direction:column}
header{display:flex;align-items:center;justify-content:space-between;gap:16px}
.brand{display:inline-flex;align-items:center;gap:10px;color:var(--ink);text-decoration:none}
.brand-mark{width:30px;height:30px;border-radius:8px;background:var(--btn-bg);color:var(--btn-fg);display:grid;place-items:center;flex:none;box-shadow:var(--shadow-sm)}
.brand-name{font-size:15px;font-weight:600;letter-spacing:-.02em}
.controls{display:inline-flex;align-items:center;gap:8px}
.lang-wrap{position:relative;display:inline-flex;align-items:center}
.lang-icon{position:absolute;left:10px;color:var(--ink-3);pointer-events:none;display:flex}
.lang-chevron{position:absolute;right:9px;color:var(--ink-3);pointer-events:none;display:flex}
.lang-select{
  appearance:none;-webkit-appearance:none;
  height:32px;padding:0 28px 0 30px;border-radius:9px;
  border:1px solid var(--border-strong);background:var(--pill);
  color:var(--ink);font:400 12.5px/1 inherit;cursor:pointer;
  transition:border-color .15s,background .15s;
}
.lang-select:hover{background:var(--surface-hover);border-color:var(--ink-3)}
.lang-select:focus-visible{outline:none;border-color:var(--focus);box-shadow:0 0 0 3px var(--focus-ring)}
.theme-btn{
  width:32px;height:32px;padding:0;border-radius:9px;
  border:1px solid var(--border-strong);background:var(--pill);color:var(--ink-2);
  display:grid;place-items:center;cursor:pointer;
  transition:border-color .15s,background .15s,color .15s;
}
.theme-btn:hover{background:var(--surface-hover);border-color:var(--ink-3);color:var(--ink)}
.theme-btn:focus-visible{outline:none;border-color:var(--focus);box-shadow:0 0 0 3px var(--focus-ring)}
.theme-btn .icon-sun{display:none}
[data-theme="dark"] .theme-btn .icon-sun{display:block}
[data-theme="dark"] .theme-btn .icon-moon{display:none}
main{flex:1;display:flex;flex-direction:column;align-items:center;justify-content:center;text-align:center;padding:clamp(44px,8vh,88px) 0 44px}
h1{margin:0;max-width:16ch;font-size:clamp(44px,6.4vw,72px);line-height:1.06;font-weight:680;letter-spacing:-.04em;overflow-wrap:anywhere;text-wrap:balance}
.lede{margin:20px 0 0;max-width:560px;font-size:clamp(15px,1.5vw,16.5px);line-height:1.72;color:var(--ink-2);text-wrap:balance}
nav{display:flex;flex-wrap:wrap;justify-content:center;gap:12px;margin-top:34px}
a.btn{
  display:inline-flex;align-items:center;justify-content:center;gap:8px;
  height:44px;padding:0 22px;border-radius:11px;font-size:14px;font-weight:500;
  text-decoration:none;color:var(--ink);border:1px solid var(--border-strong);
  background:var(--surface);box-shadow:var(--shadow-sm);
  transition:transform .15s ease,border-color .15s ease,background .15s ease;
}
a.btn:hover{background:var(--surface-hover);border-color:var(--ink-3)}
a.btn.primary{background:var(--btn-bg);color:var(--btn-fg);border-color:var(--btn-bg)}
a.btn.primary:hover{background:var(--btn-hover);border-color:var(--btn-hover);transform:translateY(-1px)}
a.btn svg{width:15px;height:15px;flex:none;transition:transform .15s ease}
a.btn.primary:hover svg{transform:translateX(2px)}
a.btn:focus-visible{outline:none;box-shadow:0 0 0 3px var(--focus-ring)}
ol.strip{
  list-style:none;margin:0 auto;padding:0;width:100%;max-width:840px;
  background:var(--surface);border:1px solid var(--border);border-radius:16px;
  box-shadow:var(--shadow-card);display:grid;grid-template-columns:repeat(3,1fr);overflow:hidden;
}
ol.strip li{padding:20px 24px;position:relative;display:flex;flex-direction:column;gap:6px}
ol.strip li:not(:last-child)::after{content:"";position:absolute;top:18px;bottom:18px;right:0;width:1px;background:var(--border)}
.cell-top{display:flex;align-items:center;justify-content:space-between;gap:8px;margin-bottom:2px}
.num{font-size:11px;letter-spacing:.08em;color:var(--ink-3)}
.state-tag{display:inline-flex;align-items:center;gap:5px;font-size:12px;color:var(--ink-3)}
.state-icon{width:16px;height:16px;border-radius:50%;display:grid;place-items:center;background:var(--surface-subtle);color:var(--ink-3)}
li.done .state-tag{color:var(--ok-text)}
li.done .state-icon{background:var(--ok-soft);color:var(--ok)}
li.now .state-tag{color:var(--ink)}
li.now .state-icon{background:color-mix(in srgb,var(--ink) 10%,transparent);color:var(--ink)}
.title{font-size:15px;font-weight:600;color:var(--ink);letter-spacing:-.01em}
.desc{font-size:12.5px;color:var(--ink-3)}
footer{display:flex;align-items:center;justify-content:space-between;gap:16px;padding-top:26px;font-size:12px;color:var(--ink-3)}
footer a{color:inherit;text-decoration:none;text-underline-offset:3px}
footer a:hover{color:var(--ink-2);text-decoration:underline}
@media(max-width:720px){
  ol.strip{grid-template-columns:1fr}
  ol.strip li:not(:last-child)::after{top:auto;left:20px;right:20px;bottom:0;width:auto;height:1px}
}
@media(prefers-reduced-motion:reduce){*{transition:none!important}}
</style>
</head>
<body class="{{.Status}}">
{{- $ready := eq .Status "ready"}}{{$installing := eq .Status "installing"}}
<div class="backdrop" aria-hidden="true"></div>
<div class="page">
<header>
  <span class="brand">
    <span class="brand-mark" aria-hidden="true">
      <svg width="16" height="16" viewBox="0 0 20 20" fill="none"><path d="M10 3.2L16.2 16.5H13.6L12.2 13.3H7.8L6.4 16.5H3.8L10 3.2ZM11.35 11.2L10 8L8.65 11.2H11.35Z" fill="currentColor"/></svg>
    </span>
    <span class="brand-name">{{.Name}}</span>
  </span>
  <div class="controls">
    <div class="lang-wrap">
      <span class="lang-icon" aria-hidden="true">
        <svg width="14" height="14" viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="1.5"><circle cx="10" cy="10" r="7.5"/><path d="M2.8 10h14.4M10 2.5c2 2.1 3 4.6 3 7.5s-1 5.4-3 7.5c-2-2.1-3-4.6-3-7.5s1-5.4 3-7.5Z"/></svg>
      </span>
      <select class="lang-select" id="lang-select" aria-label="{{index .Text "langLabel"}}">
        <option value="zh-CN"{{if eq .Locale "zh-CN"}} selected{{end}}>简体中文</option>
        <option value="en-US"{{if eq .Locale "en-US"}} selected{{end}}>English</option>
      </select>
      <span class="lang-chevron" aria-hidden="true">
        <svg width="12" height="12" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.6"><path d="M4.5 6.5L8 10l3.5-3.5" stroke-linecap="round" stroke-linejoin="round"/></svg>
      </span>
    </div>
    <button type="button" class="theme-btn" id="theme-toggle" aria-label="{{index .Text "themeToggle"}}" title="{{index .Text "themeToggle"}}">
      <svg class="icon-moon" width="15" height="15" viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="1.6"><path d="M16.5 11.8A6.8 6.8 0 0 1 8.2 3.5a6.8 6.8 0 1 0 8.3 8.3Z" stroke-linejoin="round"/></svg>
      <svg class="icon-sun" width="15" height="15" viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="1.6"><circle cx="10" cy="10" r="3.5"/><path d="M10 2.5v2M10 15.5v2M4.7 4.7l1.4 1.4M13.9 13.9l1.4 1.4M2.5 10h2M15.5 10h2M4.7 15.3l1.4-1.4M13.9 6.1l1.4-1.4" stroke-linecap="round"/></svg>
    </button>
  </div>
</header>

<main>
  <h1>{{.Name}}</h1>
  {{if $ready}}<p class="lede" data-t="ledeReady">{{index .Text "ledeReady"}}</p>
  {{else}}<p class="lede" data-t="ledeSetup">{{index .Text "ledeSetup"}}</p>{{end}}
  <nav id="welcome-nav" aria-label="{{index .Text "ariaNav"}}">
  {{- if and (not $ready) .InstallURL}}
    <a class="btn primary" href="{{.InstallURL}}"><span data-t="actionInstall">{{index .Text "actionInstall"}}</span><svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.6" aria-hidden="true"><path d="M3.5 8h9M9 4.5L12.5 8 9 11.5" stroke-linecap="round" stroke-linejoin="round"/></svg></a>
  {{- else if .AdminURL}}
    <a class="btn primary" href="{{.AdminURL}}"><span data-t="{{if $ready}}actionAdmin{{else}}actionInstall{{end}}">{{if $ready}}{{index .Text "actionAdmin"}}{{else}}{{index .Text "actionInstall"}}{{end}}</span><svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.6" aria-hidden="true"><path d="M3.5 8h9M9 4.5L12.5 8 9 11.5" stroke-linecap="round" stroke-linejoin="round"/></svg></a>
  {{- end}}
  {{- if .DocsURL}}
    <a class="btn" href="{{.DocsURL}}"><svg viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" aria-hidden="true"><path d="M4.5 2.5h5.2L12.5 5.3v8.2a1 1 0 0 1-1 1h-7a1 1 0 0 1-1-1v-10a1 1 0 0 1 1-1Z" stroke-linejoin="round"/><path d="M9.5 2.5v3h3M5.8 8.2h4.4M5.8 10.8h3" stroke-linecap="round"/></svg><span data-t="actionDocs">{{index .Text "actionDocs"}}</span></a>
  {{- end}}
  </nav>
</main>

<ol class="strip" id="welcome-progress" aria-label="{{index .Text "ariaProgress"}}">
  <li class="{{if or $installing $ready}}done{{else}}now{{end}}">
    <div class="cell-top">
      <span class="num mono">01</span>
      <span class="state-tag">
        <span class="state-icon" aria-hidden="true">{{if or $installing $ready}}<svg width="10" height="10" viewBox="0 0 12 12" fill="none" stroke="currentColor" stroke-width="2"><path d="M2.5 6.2L5 8.7L9.5 3.5" stroke-linecap="round" stroke-linejoin="round"/></svg>{{else}}<svg width="6" height="6" viewBox="0 0 6 6"><circle cx="3" cy="3" r="3" fill="currentColor"/></svg>{{end}}</span>
        <span data-t="{{if or $installing $ready}}statusConnected{{else}}statusNext{{end}}">{{if or $installing $ready}}{{index .Text "statusConnected"}}{{else}}{{index .Text "statusNext"}}{{end}}</span>
      </span>
    </div>
    <span class="title" data-t="step1Title">{{index .Text "step1Title"}}</span>
    <span class="desc" data-t="step1Desc">{{index .Text "step1Desc"}}</span>
  </li>
  <li class="{{if $ready}}done{{else if $installing}}now{{end}}">
    <div class="cell-top">
      <span class="num mono">02</span>
      <span class="state-tag">
        <span class="state-icon" aria-hidden="true">{{if $ready}}<svg width="10" height="10" viewBox="0 0 12 12" fill="none" stroke="currentColor" stroke-width="2"><path d="M2.5 6.2L5 8.7L9.5 3.5" stroke-linecap="round" stroke-linejoin="round"/></svg>{{else if $installing}}<svg width="6" height="6" viewBox="0 0 6 6"><circle cx="3" cy="3" r="3" fill="currentColor"/></svg>{{else}}<svg width="6" height="6" viewBox="0 0 6 6"><circle cx="3" cy="3" r="2" fill="none" stroke="currentColor" stroke-width="1.2"/></svg>{{end}}</span>
        <span data-t="{{if $ready}}statusCreated{{else if $installing}}statusNext{{else}}statusWaiting{{end}}">{{if $ready}}{{index .Text "statusCreated"}}{{else if $installing}}{{index .Text "statusNext"}}{{else}}{{index .Text "statusWaiting"}}{{end}}</span>
      </span>
    </div>
    <span class="title" data-t="step2Title">{{index .Text "step2Title"}}</span>
    <span class="desc" data-t="step2Desc">{{index .Text "step2Desc"}}</span>
  </li>
  <li class="{{if $ready}}done{{end}}">
    <div class="cell-top">
      <span class="num mono">03</span>
      <span class="state-tag">
        <span class="state-icon" aria-hidden="true">{{if $ready}}<svg width="10" height="10" viewBox="0 0 12 12" fill="none" stroke="currentColor" stroke-width="2"><path d="M2.5 6.2L5 8.7L9.5 3.5" stroke-linecap="round" stroke-linejoin="round"/></svg>{{else}}<svg width="6" height="6" viewBox="0 0 6 6"><circle cx="3" cy="3" r="2" fill="none" stroke="currentColor" stroke-width="1.2"/></svg>{{end}}</span>
        <span data-t="{{if $ready}}statusLive{{else}}statusWaiting{{end}}">{{if $ready}}{{index .Text "statusLive"}}{{else}}{{index .Text "statusWaiting"}}{{end}}</span>
      </span>
    </div>
    <span class="title" data-t="step3Title">{{index .Text "step3Title"}}</span>
    <span class="desc" data-t="step3Desc">{{index .Text "step3Desc"}}</span>
  </li>
</ol>

<footer>
  <span data-t="footerPowered">{{index .Text "footerPowered"}}</span>
  {{if .DocsURL}}<a href="{{.DocsURL}}" data-t="footerDocs">{{index .Text "footerDocs"}}</a>{{end}}
</footer>
</div>

<script>
(() => {
  const dict = {
    'en-US': {
      langLabel: 'Language',
      themeToggle: 'Toggle color theme',
      ledeReady: 'Your modular Go application is live. Open the administration panel to manage content, modules, and settings, or browse the OpenAPI reference.',
      ledeSetup: 'Your project is ready for setup. Connect a database and create the first administrator account — it takes about a minute.',
      actionAdmin: 'Open administration',
      actionInstall: 'Continue installation',
      actionDocs: 'API documentation',
      step1Title: 'Database',
      step1Desc: 'SQLite, MySQL, or PostgreSQL storage',
      step2Title: 'Administrator',
      step2Desc: 'Owner account and permissions',
      step3Title: 'Launch',
      step3Desc: 'HTTP server, queue, and OpenAPI',
      statusConnected: 'Connected',
      statusCreated: 'Created',
      statusLive: 'Live',
      statusNext: 'Next step',
      statusWaiting: 'Waiting',
      footerPowered: 'Powered by Aula',
      footerDocs: 'OpenAPI Reference',
      ariaNav: 'Application links',
      ariaProgress: 'Setup progress'
    },
    'zh-CN': {
      langLabel: '选择语言',
      themeToggle: '切换深浅色主题',
      ledeReady: '模块化 Go 应用平台已就绪。前往管理后台配置内容、扩展模块与系统服务，或直接查阅 OpenAPI 接口文档。',
      ledeSetup: '项目已准备就绪。连接数据库并创建首个管理员账号，约一分钟即可完成初始化。',
      actionAdmin: '进入管理后台',
      actionInstall: '继续初始化安装',
      actionDocs: 'API 接口文档',
      step1Title: '数据库',
      step1Desc: 'SQLite / MySQL / PostgreSQL 存储',
      step2Title: '管理员',
      step2Desc: '超级管理员账号与权限',
      step3Title: '启动就绪',
      step3Desc: 'HTTP 服务、队列与 OpenAPI',
      statusConnected: '已连接',
      statusCreated: '已创建',
      statusLive: '运行中',
      statusNext: '下一步',
      statusWaiting: '待完成',
      footerPowered: 'Powered by Aula',
      footerDocs: 'OpenAPI 文档',
      ariaNav: '应用入口',
      ariaProgress: '初始化进度'
    }
  }
  const serverLang = {{printf "%q" .Locale}}
  const hasAccept = {{.HasAccept}}
  const stored = (() => { try { return localStorage.getItem('aula.lang') || localStorage.getItem('aula.install.lang') } catch { return null } })()
  function detectBrowser() {
    const list = Array.isArray(navigator.languages) && navigator.languages.length ? navigator.languages : [navigator.language || '']
    for (const item of list) {
      const low = String(item || '').toLowerCase()
      if (low.startsWith('zh')) return 'zh-CN'
      if (low.startsWith('en')) return 'en-US'
    }
    return 'en-US'
  }
  let lang = dict[stored] ? stored : (hasAccept ? serverLang : detectBrowser())
  const select = document.getElementById('lang-select')
  const themeBtn = document.getElementById('theme-toggle')

  function applyLang(next) {
    lang = dict[next] ? next : 'en-US'
    const msgs = dict[lang]
    document.documentElement.lang = lang
    select.value = lang
    select.setAttribute('aria-label', msgs.langLabel)
    themeBtn.setAttribute('aria-label', msgs.themeToggle)
    themeBtn.setAttribute('title', msgs.themeToggle)
    document.getElementById('welcome-nav')?.setAttribute('aria-label', msgs.ariaNav)
    document.getElementById('welcome-progress')?.setAttribute('aria-label', msgs.ariaProgress)
    document.querySelectorAll('[data-t]').forEach(el => {
      const val = msgs[el.dataset.t]
      if (val !== undefined) el.textContent = val
    })
  }

  select.addEventListener('change', () => {
    try { localStorage.setItem('aula.lang', select.value) } catch {}
    applyLang(select.value)
  })

  themeBtn.addEventListener('click', () => {
    const next = document.documentElement.getAttribute('data-theme') === 'dark' ? 'light' : 'dark'
    document.documentElement.setAttribute('data-theme', next)
    try { localStorage.setItem('aula.theme', next) } catch {}
  })

  applyLang(lang)
})()
</script>
</body>
</html>`))
