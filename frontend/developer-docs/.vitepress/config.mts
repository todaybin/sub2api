import { copyFile, readdir } from 'node:fs/promises'
import { resolve } from 'node:path'
import { defineConfig } from 'vitepress'

export default defineConfig({
  title: '开放平台开发文档',
  description: '开放平台模型调用、应用积分与支付对接',
  lang: 'zh-CN',
  base: '/developer-docs/',
  cleanUrls: true,
  outDir: '../../backend/internal/web/dist/developer-docs',
  lastUpdated: false,
  head: [
    ['link', { rel: 'icon', href: '/logo.svg' }],
  ],
  themeConfig: {
    nav: [{ text: '接入指南', link: '/' }, { text: '接口参考', link: '/reference' }],
    sidebar: [
      { text: '开始接入', items: [
        { text: '接入场景', link: '/' },
        { text: 'OAuth2 应用管理', link: '/oauth2' },
        { text: '开通应用与签发密钥', link: '/quick-start' },
      ] },
      { text: '集成指南', items: [
        { text: '调用模型与传递用户标识', link: '/inference' },
        { text: '套餐、支付二维码与到账', link: '/payment' },
        { text: '应用计费模式与用量查询', link: '/wallets' },
        { text: '第三方专用账号', link: '/accounts' },
        { text: '回调验签与账单补拉', link: '/webhooks' },
      ] },
      { text: '接口参考', items: [
        { text: '完整接口清单', link: '/endpoints' },
        { text: '应用接口与错误码', link: '/reference' },
        { text: '用户中心与管理员', link: '/administration' },
      ] },
    ],
    outline: { level: [2, 3], label: '本页目录' },
    search: {
      provider: 'local',
      options: {
        translations: {
          button: { buttonText: '搜索文档', buttonAriaLabel: '搜索文档' },
          modal: { noResultsText: '未找到结果', resetButtonTitle: '清空搜索' },
        },
      },
    },
    sidebarMenuLabel: '菜单',
    returnToTopLabel: '返回顶部',
    darkModeSwitchLabel: '外观',
    docFooter: { prev: '上一页', next: '下一页' },
  },
  transformHtml(html) {
    // 后端按请求注入 CSP nonce，允许 VitePress 初始化与页面数据脚本。
    return html.replace(/<script(?=[\s>])(?![^>]*\bsrc=)/g, '<script nonce="__CSP_NONCE_VALUE__"')
  },
  async buildEnd({ root, outDir }) {
    const markdown = (await readdir(root, { withFileTypes: true }))
      .filter(entry => entry.isFile() && entry.name.endsWith('.md'))
      .map(entry => entry.name)
    await Promise.all([
      ...markdown.map(name => copyFile(resolve(root, name), resolve(outDir, name))),
      ...['open-platform.openapi.json', 'llms.txt'].map(name =>
        copyFile(resolve(root, '../public', name), resolve(outDir, name))),
    ])
  },
})
