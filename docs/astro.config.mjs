import { defineConfig } from 'astro/config';
import vela from '@duxweb/vela';

export default defineConfig({
  site: 'https://duxweb.github.io',
  base: '/aula',
  integrations: [
    vela({
      title: 'Aula',
      description: 'Single-binary modular Go application & admin platform built on Runa, Oro, and Lumi.',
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
        { label: 'Docs', translations: { 'zh-CN': '文档' }, slug: 'guide/quick-start' },
        { label: 'AI & Agent', translations: { 'zh-CN': 'AI 与 Agent' }, slug: 'extending/ai' },
        { label: 'Skills', translations: { 'zh-CN': 'AI Skills' }, slug: 'extending/skills' },
        { label: 'Modules', translations: { 'zh-CN': '官方模块' }, slug: 'ecosystem/modules' },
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
              label: 'Start',
              translations: { 'zh-CN': '开始' },
              items: [
                { label: 'Overview', translations: { 'zh-CN': '概览' }, slug: '' },
                { label: 'Quick Start', translations: { 'zh-CN': '快速开始' }, slug: 'guide/quick-start' },
                { label: 'Installation', translations: { 'zh-CN': '安装与数据库' }, slug: 'guide/installation' },
                { label: 'HTTP & Home', translations: { 'zh-CN': 'HTTP 与首页' }, slug: 'guide/http' },
              ],
            },
            {
              label: 'Core Platform',
              translations: { 'zh-CN': '核心平台' },
              items: [
                { label: 'Modules & RBAC', translations: { 'zh-CN': '模块与权限' }, slug: 'core/modules' },
                { label: 'API & Stats', translations: { 'zh-CN': 'API 与统计' }, slug: 'core/api-and-stats' },
                { label: 'JSON Pages', translations: { 'zh-CN': 'JSON 页面' }, slug: 'core/admin-pages' },
                { label: 'Frontend Base', translations: { 'zh-CN': '前端基础包' }, slug: 'core/frontend' },
                { label: 'Storage', translations: { 'zh-CN': '存储与上传' }, slug: 'core/storage' },
              ],
            },
            {
              label: 'Extensibility & AI',
              translations: { 'zh-CN': '扩展与 AI' },
              items: [
                { label: 'Plugins', translations: { 'zh-CN': '签名插件' }, slug: 'extending/plugins' },
                { label: 'AI & MCP', translations: { 'zh-CN': 'AI 与 MCP' }, slug: 'extending/ai' },
                { label: 'Agent Skills', translations: { 'zh-CN': 'Agent Skills' }, slug: 'extending/skills' },
              ],
            },
            {
              label: 'Ecosystem & Reference',
              translations: { 'zh-CN': '生态与工程' },
              items: [
                { label: 'Official Modules', translations: { 'zh-CN': '官方模块' }, slug: 'ecosystem/modules' },
                { label: 'Performance', translations: { 'zh-CN': '性能基准' }, slug: 'performance' },
                { label: 'Development', translations: { 'zh-CN': '开发与验证' }, slug: 'reference/development' },
              ],
            },
          ],
        },
      },
    }),
  ],
});
