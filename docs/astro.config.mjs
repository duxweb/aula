import { defineConfig } from 'astro/config';
import vela from '@duxweb/vela';

export default defineConfig({
  site: 'https://duxweb.github.io',
  base: '/aula',
  integrations: [
    vela({
      title: 'Aula',
      description: 'AI-Driven Go Admin Framework built on Runa, Oro, and zero-build Lumi JSON UI.',
      favicon: '/favicon.svg',
      theme: {
        accent: '#4f46e5',
        dark: '#818cf8',
      },
      meta: {
        keywords: ['go admin', 'modular platform', 'runa', 'oro', 'lumi', 'json ui', 'mcp', 'openapi'],
        twitter: '@duxweb',
      },
      nav: [
        { label: 'Getting Started', translations: { 'zh-CN': '快速上手' }, slug: 'guide/quick-start' },
        { label: 'First Module', translations: { 'zh-CN': '首个模块' }, slug: 'guide/first-module' },
        { label: 'JSON Pages', translations: { 'zh-CN': 'JSON 页面' }, slug: 'ui/json-pages' },
        { label: 'AI Dev', translations: { 'zh-CN': 'AI 开发' }, slug: 'advanced/ai-dev' },
        { label: 'Live Demo', translations: { 'zh-CN': '在线演示' }, href: 'https://duxweb.github.io/lumi/demo/', external: true },
        { label: 'Performance', translations: { 'zh-CN': '性能基准' }, slug: 'performance' },
        { label: 'GitHub', href: 'https://github.com/duxweb/aula', external: true },
      ],
      components: {
        Hero: './src/components/HomeHero.astro',
      },
      customCss: ['./src/styles/home.css', './src/styles/aula-home.css'],
      social: [{ icon: 'github', label: 'GitHub', href: 'https://github.com/duxweb/aula' }],
      versions: [{ label: 'v0.x', href: 'https://duxweb.github.io/aula/' }],
      editLink: {
        pattern: 'https://github.com/duxweb/aula/edit/main/docs/src/content/docs/:path',
        label: 'Edit this page',
        translations: { 'zh-CN': '编辑此页' },
      },
      tableOfContents: { minHeadingLevel: 2, maxHeadingLevel: 3 },
      mermaid: true,
      defaultLocale: 'root',
      locales: {
        root: { label: 'English', lang: 'en' },
        'zh-cn': { label: '简体中文', lang: 'zh-CN' },
      },
      docs: {
        main: {
          match: '/',
          sidebar: [
            {
              label: 'Getting Started',
              translations: { 'zh-CN': '快速上手' },
              items: [
                { label: 'Overview', translations: { 'zh-CN': '概览' }, slug: '' },
                { label: 'Quick Start', translations: { 'zh-CN': '快速开始' }, slug: 'guide/quick-start' },
                { label: 'First CRUD Module', translations: { 'zh-CN': '首个 CRUD 模块' }, slug: 'guide/first-module' },
                { label: 'Install & Deploy', translations: { 'zh-CN': '安装与部署' }, slug: 'guide/deployment' },
              ],
            },
            {
              label: 'Backend Development',
              translations: { 'zh-CN': '后端开发' },
              items: [
                { label: 'Modules & Lifecycle', translations: { 'zh-CN': '模块与生命周期' }, slug: 'backend/modules' },
                { label: 'Models & ORM', translations: { 'zh-CN': '数据模型与 ORM' }, slug: 'backend/database' },
                { label: 'Admin API & CRUD', translations: { 'zh-CN': '后台接口与 CRUD' }, slug: 'backend/admin-api' },
                { label: 'RBAC & Data Scope', translations: { 'zh-CN': '权限与数据范围' }, slug: 'backend/rbac-scope' },
                { label: 'Menus, Dicts & Widgets', translations: { 'zh-CN': '菜单、字典与看板' }, slug: 'backend/admin-meta' },
                { label: 'Events, Jobs & Storage', translations: { 'zh-CN': '事件、任务与存储' }, slug: 'backend/infra' },
              ],
            },
            {
              label: 'UI & Pages',
              translations: { 'zh-CN': '前端页面开发' },
              items: [
                { label: 'JSON Pages', translations: { 'zh-CN': 'JSON 页面开发' }, slug: 'ui/json-pages' },
                { label: 'Common UI Patterns', translations: { 'zh-CN': '常用页面范式' }, slug: 'ui/patterns' },
                { label: 'JS Extensions & Base', translations: { 'zh-CN': 'JS 扩展与前端包' }, slug: 'ui/js-extensions' },
              ],
            },
            {
              label: 'Advanced & AI',
              translations: { 'zh-CN': '进阶与 AI' },
              items: [
                { label: 'Open API & Stats', translations: { 'zh-CN': '对外 API 与统计' }, slug: 'advanced/api-stats' },
                { label: 'Signed Plugins', translations: { 'zh-CN': '签名插件开发' }, slug: 'advanced/plugins' },
                { label: 'AI-Assisted Dev', translations: { 'zh-CN': 'AI 辅助开发' }, slug: 'advanced/ai-dev' },
                { label: 'Built-in AI & MCP', translations: { 'zh-CN': '后台 AI 与 MCP' }, slug: 'advanced/ai-agent' },
              ],
            },
            {
              label: 'Engineering & Reference',
              translations: { 'zh-CN': '工程与参考' },
              items: [
                { label: 'CLI & Testing', translations: { 'zh-CN': 'CLI 与测试验证' }, slug: 'reference/cli-testing' },
                { label: 'Official Modules', translations: { 'zh-CN': '官方模块目录' }, slug: 'reference/modules' },
                { label: 'Performance', translations: { 'zh-CN': '性能基准' }, slug: 'performance' },
              ],
            },
          ],
        },
      },
    }),
  ],
});
