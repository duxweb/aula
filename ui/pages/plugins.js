// Plugins: installed process plugins and the module market. Built from Lumi
// page and UI components; the few layout rules below use Lumi's theme tokens,
// so the page follows the theme and dark mode like every other admin page.
const STYLE = `
.aula-plugins__toolbar{display:flex;align-items:center;justify-content:space-between;gap:var(--lumi-space-3);flex-wrap:wrap}
.aula-plugins__notice{display:flex;align-items:center;gap:var(--lumi-space-3)}
.aula-plugins__notice>:first-child{flex:1;min-width:0}
.aula-plugins__grid{display:grid;grid-template-columns:repeat(auto-fill,minmax(320px,1fr));gap:var(--lumi-space-4)}
.aula-plugins__card{display:flex;flex-direction:column;gap:var(--lumi-space-4);min-width:0;padding:var(--lumi-space-5);border:1px solid var(--border);border-radius:var(--lumi-radius-panel);background:var(--card);transition:border-color .15s}
.aula-plugins__card:hover{border-color:color-mix(in srgb,var(--foreground) 18%,var(--border))}
.aula-plugins__head{display:flex;align-items:flex-start;gap:var(--lumi-space-3);min-width:0}
.aula-plugins__mark{flex:none;display:grid;place-items:center;width:40px;height:40px;border-radius:10px;background:var(--muted);color:var(--foreground);font-weight:600;font-size:15px;text-transform:uppercase}
.aula-plugins__title{flex:1;min-width:0}
.aula-plugins__name{display:flex;align-items:center;gap:var(--lumi-space-2);min-width:0;font-weight:600;line-height:1.3}
.aula-plugins__name>span:first-child{overflow:hidden;text-overflow:ellipsis;white-space:nowrap}
.aula-plugins__version{flex:none;padding:1px 6px;border-radius:6px;background:var(--muted);color:var(--muted-foreground);font:500 11px/1.5 ui-monospace,SFMono-Regular,Menlo,monospace}
.aula-plugins__desc{margin:4px 0 0;color:var(--muted-foreground);font-size:var(--lumi-fs-label);line-height:1.5;display:-webkit-box;-webkit-line-clamp:2;-webkit-box-orient:vertical;overflow:hidden}
.aula-plugins__error{margin:0;padding:var(--lumi-space-2) var(--lumi-space-3);border-radius:var(--lumi-radius-control);background:color-mix(in srgb,var(--destructive) 10%,transparent);color:var(--destructive);font:12px/1.5 ui-monospace,SFMono-Regular,Menlo,monospace;word-break:break-word}
.aula-plugins__foot{display:flex;align-items:center;justify-content:space-between;gap:var(--lumi-space-2);margin-top:auto;padding-top:var(--lumi-space-3);border-top:1px solid var(--border)}
.aula-plugins__actions{display:flex;align-items:center;gap:var(--lumi-space-1)}
.aula-plugins__command{display:flex;align-items:center;gap:var(--lumi-space-2);min-width:0;flex:1}
.aula-plugins__command code{flex:1;min-width:0;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;padding:5px 8px;border-radius:var(--lumi-radius-control);background:var(--muted);font:12px/1.4 ui-monospace,SFMono-Regular,Menlo,monospace}
`

export default function (runtime) {
  const { createElement: h, Fragment, useCallback, useEffect, useRef, useState } = runtime.React
  const ui = runtime.ui
  const admin = runtime.admin

  return function Plugins() {
    const lumi = runtime.lumi.useLumi()
    const { t } = ui.useUiText()
    const [view, setView] = useState('installed')
    const [plugins, setPlugins] = useState([])
    const [market, setMarket] = useState([])
    const [loading, setLoading] = useState(true)
    const [supported, setSupported] = useState(true)
    const [busy, setBusy] = useState('')
    const [error, setError] = useState('')
    const [changed, setChanged] = useState(false)
    const [copied, setCopied] = useState('')
    const fileInput = useRef(null)

    const load = useCallback(async signal => {
      const provider = lumi.getDataProvider()
      const [installed, available] = await Promise.all([
        provider.custom({ url: 'plugins', method: 'GET', signal }),
        provider.custom({ url: 'plugins/market', method: 'GET', signal }),
      ])
      setPlugins(installed.data ?? [])
      setSupported(installed.raw?.meta?.supported !== false)
      setMarket(available.data ?? [])
    }, [lumi])

    useEffect(() => {
      const controller = new AbortController()
      load(controller.signal)
        .catch(failure => { if (!controller.signal.aborted) setError(failure.message) })
        .finally(() => { if (!controller.signal.aborted) setLoading(false) })
      return () => controller.abort()
    }, [load])

    // Runs one write at a time; `key` marks which control shows the spinner.
    async function run(key, action) {
      if (busy) return
      setBusy(key)
      setError('')
      try {
        const result = await action(lumi.getDataProvider())
        if (result.data?.reload || !window.LumiAdmin?.current?.refresh)
          setChanged(true)
        else
          await window.LumiAdmin.current.refresh()
        await load()
      }
      catch (failure) {
        setError(failure.message)
      }
      finally {
        setBusy('')
      }
    }

    function upload(event) {
      const file = event.target.files?.[0]
      event.target.value = ''
      if (!file) return
      const body = new FormData()
      body.append('file', file)
      setView('installed')
      run('upload', provider => provider.custom({ url: 'plugins/install', method: 'POST', payload: body }))
    }

    function copy(text) {
      navigator.clipboard?.writeText(text).then(() => {
        setCopied(text)
        setTimeout(() => setCopied(current => (current === text ? '' : current)), 1500)
      })
    }

    const pluginURL = (id, suffix = '') => 'plugins/' + encodeURIComponent(id) + suffix

    function status(item) {
      if (item.last_error) return h(ui.LumiBadge, { label: t('aula.plugins.failed', 'Error'), tone: 'danger', appearance: 'soft' })
      if (!item.enabled) return h(ui.LumiBadge, { label: t('aula.plugins.disabled', 'Disabled'), tone: 'neutral', appearance: 'outline' })
      if (item.running) return h(ui.LumiBadge, { label: t('aula.plugins.running', 'Running'), tone: 'success', appearance: 'soft' })
      return h(ui.LumiBadge, { label: t('aula.plugins.stopped', 'Stopped'), tone: 'warning', appearance: 'soft' })
    }

    function head(name, version, description, badge) {
      return h('div', { className: 'aula-plugins__head' },
        h('span', { className: 'aula-plugins__mark', 'aria-hidden': true }, (name || '?').replace(/^.*\//, '').slice(0, 1)),
        h('div', { className: 'aula-plugins__title' },
          h('div', { className: 'aula-plugins__name' },
            h('span', { title: name }, name),
            version ? h('span', { className: 'aula-plugins__version' }, version) : null),
          description ? h('p', { className: 'aula-plugins__desc' }, description) : null),
        badge)
    }

    function installedCard(item) {
      const key = item.id
      return h('article', { key, className: 'aula-plugins__card' },
        head(item.id, item.version, item.description, status(item)),
        item.last_error ? h('p', { className: 'aula-plugins__error' }, item.last_error) : null,
        h('div', { className: 'aula-plugins__foot' },
          h(ui.LumiSwitch, {
            label: item.enabled ? t('aula.plugins.enabled', 'Enabled') : t('aula.plugins.disabled', 'Disabled'),
            value: Boolean(item.enabled),
            disabled: Boolean(busy) || !supported,
            onChange: () => run(key + ':toggle', provider => provider.custom({ url: pluginURL(key, item.enabled ? '/disable' : '/enable'), method: 'POST' })),
          }),
          h('div', { className: 'aula-plugins__actions' },
            item.enabled && !item.running
              ? h(ui.LumiButton, {
                  label: t('aula.plugins.restart', 'Restart'), icon: 'refresh', appearance: 'ghost', size: 'sm',
                  loading: busy === key + ':restart', disabled: Boolean(busy) || !supported,
                  onClick: () => run(key + ':restart', provider => provider.custom({ url: pluginURL(key, '/enable'), method: 'POST' })),
                })
              : null,
            h(ui.LumiPopconfirm, {
              label: t('aula.plugins.uninstall', 'Uninstall'), appearance: 'ghost', size: 'sm', tone: 'danger',
              title: t('aula.plugins.removeTitle', 'Uninstall {name}?', { name: key }),
              description: t('aula.plugins.removeConfirm', 'Business tables are kept, so reinstalling restores the data.'),
              confirmText: t('aula.plugins.uninstall', 'Uninstall'),
              disabled: Boolean(busy),
              onConfirm: () => run(key + ':remove', provider => provider.custom({ url: pluginURL(key), method: 'DELETE' })),
            }))))
    }

    function marketCard(item) {
      const command = 'aula module add ' + item.name
      const installed = plugins.find(plugin => plugin.id === item.name)
      return h('article', { key: item.name, className: 'aula-plugins__card' },
        head(item.name, item.version, item.description || t('aula.plugins.noDescription', 'No description.'),
          installed ? h(ui.LumiBadge, { label: t('aula.plugins.installedBadge', 'Installed'), tone: 'neutral', appearance: 'soft' }) : null),
        h('div', { className: 'aula-plugins__foot' },
          item.plugin_available
            ? h(Fragment, null,
                h('span', { style: { color: 'var(--muted-foreground)', fontSize: 'var(--lumi-fs-label)' } }, t('aula.plugins.processPlugin', 'Process plugin')),
                h(ui.LumiButton, {
                  label: installed ? t('aula.plugins.upgrade', 'Upgrade') : t('aula.plugins.installAction', 'Install'),
                  icon: 'download', size: 'sm', appearance: installed ? 'outline' : 'solid',
                  loading: busy === 'market:' + item.name, disabled: Boolean(busy) || !supported,
                  onClick: () => run('market:' + item.name, provider => provider.custom({ url: 'plugins/market/install', method: 'POST', payload: { name: item.name, version: item.version } })),
                }))
            : h('div', { className: 'aula-plugins__command' },
                h('code', { title: command }, command),
                h(ui.LumiButton, {
                  label: copied === command ? t('aula.plugins.copied', 'Copied') : t('aula.plugins.copy', 'Copy'),
                  icon: copied === command ? 'check' : undefined, appearance: 'ghost', size: 'sm',
                  onClick: () => copy(command),
                }))))
    }

    const uploadButton = h(ui.LumiButton, {
      label: t('aula.plugins.upload', 'Upload package'), icon: 'upload', appearance: 'solid',
      loading: busy === 'upload', disabled: Boolean(busy) || !supported,
      onClick: () => fileInput.current?.click(),
    })

    let content
    if (loading) {
      content = h(admin.LumiLoadingState, null)
    }
    else if (view === 'installed') {
      content = plugins.length
        ? h('div', { className: 'aula-plugins__grid' }, ...plugins.map(installedCard))
        : h(admin.LumiEmptyState, {
            kind: 'empty',
            title: t('aula.plugins.empty', 'No plugins installed'),
            reason: t('aula.plugins.emptyHint', 'Upload a signed package, or install one from the market.'),
            nextStep: '',
            actions: market.length ? h(ui.LumiButton, { label: t('aula.plugins.browse', 'Browse the market'), appearance: 'outline', onClick: () => setView('market') }) : uploadButton,
          })
    }
    else {
      content = market.length
        ? h('div', { className: 'aula-plugins__grid' }, ...market.map(marketCard))
        : h(admin.LumiEmptyState, {
            kind: 'empty',
            title: t('aula.plugins.marketEmpty', 'The market is empty'),
            reason: t('aula.plugins.marketEmptyHint', 'No modules are published for this version yet.'),
            nextStep: '',
          })
    }

    return h(admin.LumiPage, { stack: true, ariaLabel: t('aula.plugins.title', 'Plugins') },
      h('style', null, STYLE),
      h(admin.LumiPageHeader, {
        title: t('aula.plugins.title', 'Plugins'),
        description: t('aula.plugins.description', 'Extend the admin with signed plugin packages and modules from the market.'),
        actions: uploadButton,
      }),
      h('input', { ref: fileInput, type: 'file', accept: '.tar.gz,.tgz', hidden: true, onChange: upload }),
      !supported ? h(ui.LumiAlert, { tone: 'warning', title: t('aula.plugins.unsupportedTitle', 'Plugins are unavailable'), message: t('aula.plugins.database', 'Process plugins require MySQL or PostgreSQL.') }) : null,
      error ? h(ui.LumiAlert, { tone: 'danger', title: t('aula.plugins.errorTitle', 'The action failed'), message: error }) : null,
      changed
        ? h('div', { className: 'aula-plugins__notice' },
            h(ui.LumiAlert, { tone: 'info', message: t('aula.plugins.refreshHint', 'Reload to update menus and frontend extensions.') }),
            h(ui.LumiButton, { label: t('aula.plugins.reload', 'Reload'), appearance: 'outline', onClick: () => window.location.reload() }))
        : null,
      h('div', { className: 'aula-plugins__toolbar' },
        h(admin.LumiSegmented, {
          ariaLabel: t('aula.plugins.views', 'Plugin views'),
          value: view,
          onChange: setView,
          options: [
            { value: 'installed', label: t('aula.plugins.installed', 'Installed') + (plugins.length ? ' · ' + plugins.length : '') },
            { value: 'market', label: t('aula.plugins.market', 'Market') + (market.length ? ' · ' + market.length : '') },
          ],
        })),
      content)
  }
}
