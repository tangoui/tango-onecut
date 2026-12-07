import { defineConfig, type DefaultTheme } from 'vitepress'
import { tokenizeChinese } from './search'

const base = '/tango-onecut/'
const repository = 'https://github.com/tangoui/tango-onecut'
const groups = [
  { zh: '快速开始', en: 'Get started', pages: [
    ['下载与安装', 'Download & install', '/guide/install'],
    ['剪出第一个视频', 'Make your first video', '/guide/first-video'],
  ] },
  { zh: '功能指南', en: 'Guides', pages: [
    ['草稿与时间线', 'Drafts & timeline', '/guide/timeline'],
    ['画面与合成', 'Picture & compositing', '/guide/picture'],
    ['调色与效果', 'Color & effects', '/guide/color-effects'],
    ['音频', 'Audio', '/guide/audio'],
    ['本地 AI', 'Local AI', '/guide/local-ai'],
    ['导出', 'Export', '/guide/export'],
  ] },
  { zh: '参考', en: 'Reference', pages: [
    ['快捷键', 'Keyboard shortcuts', '/shortcuts'], ['常见问题', 'FAQ', '/faq'],
  ] },
  { zh: '开发者', en: 'Developers', pages: [
    ['从源码构建', 'Build from source', '/developer/build'],
    ['架构概览', 'Architecture', '/developer/architecture'],
    ['离屏验收', 'Offscreen verification', '/developer/offscreen'],
    ['许可证与第三方组件', 'Licenses & third-party components', '/developer/license'],
  ] },
]

function localizedTheme(locale: 'zh' | 'en'): DefaultTheme.Config {
  const zh = locale === 'zh'
  const prefix = zh ? '' : '/en'
  const sidebar = groups.map(group => ({
    text: group[locale],
    items: group.pages.map(([chinese, english, path]) => ({
      text: zh ? chinese : english,
      link: prefix + path,
    })),
  }))
  return {
    nav: [0, 1, 3].map(group => ({
      text: sidebar[group].text,
      link: sidebar[group].items[group === 0 ? 1 : 0].link,
      activeMatch: `^(${sidebar[group].items.map(item => item.link).join('|')})(?:\\.html)?$`,
    })),
    sidebar,
    outline: { label: zh ? '本页目录' : 'On this page', level: [2, 3] },
    docFooter: { prev: zh ? '上一页' : 'Previous page', next: zh ? '下一页' : 'Next page' },
    editLink: { pattern: `${repository}/edit/main/site/:path`, text: zh ? '在 GitHub 上编辑此页' : 'Edit this page on GitHub' },
    lastUpdated: { text: zh ? '最后更新' : 'Last updated', formatOptions: { dateStyle: 'medium', forceLocale: true } },
    langMenuLabel: zh ? '切换语言' : 'Change language',
    darkModeSwitchLabel: zh ? '主题' : 'Appearance',
    lightModeSwitchTitle: zh ? '切换到亮色主题' : 'Switch to light theme',
    darkModeSwitchTitle: zh ? '切换到暗色主题' : 'Switch to dark theme',
    sidebarMenuLabel: zh ? '文档菜单' : 'Documentation menu',
    returnToTopLabel: zh ? '回到顶部' : 'Return to top',
    skipToContentLabel: zh ? '跳到正文' : 'Skip to content',
    notFound: {
      title: zh ? '页面找不到了' : 'Page not found',
      quote: zh ? '链接可能已移动。可以返回首页，或用顶部搜索查找文档。' : 'This page may have moved. Return home or use the search to find it.',
      linkLabel: zh ? '返回 OneCut 文档首页' : 'Return to the OneCut documentation home',
      linkText: zh ? '返回首页' : 'Back to home',
    },
    footer: { message: `${zh ? '以' : 'Released under'} <a href="${repository}/blob/main/LICENSE">AGPL-3.0-only</a>${zh ? ' 发布' : ''}` },
  }
}

export default defineConfig({
  base,
  lang: 'zh-CN',
  title: 'OneCut',
  titleTemplate: ':title · OneCut',
  appearance: { initialValue: 'dark' },
  lastUpdated: true,
  head: [
    ['link', { rel: 'icon', type: 'image/png', href: `${base}icon.png` }],
    ['meta', { property: 'og:site_name', content: 'OneCut' }],
    ['meta', { property: 'og:image', content: `https://tangoui.github.io${base}images/onecut-editor.webp` }],
  ],
  locales: {
    root: {
      label: '简体中文', lang: 'zh-CN',
      description: 'OneCut 是开源、免费、本地的视频剪辑软件，支持 macOS、Windows 和 Linux。',
      themeConfig: localizedTheme('zh'),
    },
    en: {
      label: 'English', lang: 'en',
      description: 'OneCut is a free, open-source, local video editor for macOS, Windows, and Linux.',
      themeConfig: localizedTheme('en'),
    },
  },
  themeConfig: {
    logo: '/icon.png',
    socialLinks: [{ icon: 'github', link: repository }],
    search: {
      provider: 'local',
      options: {
        miniSearch: { options: { tokenize: tokenizeChinese } },
        locales: {
          root: { translations: {
            button: { buttonText: '搜索文档', buttonAriaLabel: '搜索文档' },
            modal: {
              displayDetails: '显示详细结果', resetButtonTitle: '清空搜索',
              backButtonTitle: '关闭搜索', noResultsText: '没有找到相关内容',
              footer: { selectText: '选择', navigateText: '切换', closeText: '关闭' },
            },
          } },
        },
      },
    },
  },
})
