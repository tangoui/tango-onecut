<script setup lang="ts">
import { ArrowDownToLine, ArrowRight, AudioLines, Clapperboard, ScanLine, SlidersHorizontal, Sparkles } from 'lucide-vue-next'
import { useData, withBase } from 'vitepress'
import { computed, ref } from 'vue'

const { page, lang, theme } = useData()
const english = computed(() => lang.value === 'en')
const updated = computed(() => page.value.lastUpdated && new Intl.DateTimeFormat(lang.value, { dateStyle: 'medium' }).format(new Date(page.value.lastUpdated)))
const editUrl = computed(() => theme.value.editLink.pattern.replace(':path', page.value.relativePath))
const guide = (path: string) => withBase(`${english.value ? '/en' : ''}/guide/${path}.html`)
const features = [
  { zh: ['草稿与时间线', '把视频、音频和字幕放上多轨时间线。用吸附、分割和裁剪做出第一版。'], en: ['Drafts & timeline', 'Arrange video, audio, and captions on a multitrack timeline. Snap, split, and trim your clips.'], path: 'timeline', icon: Clapperboard },
  { zh: ['画面与合成', '用画面变换、关键帧、蒙版和抠像，把素材排进同一个画面。'], en: ['Picture & compositing', 'Combine clips with transforms, keyframes, masks, and person or chroma key cutouts.'], path: 'picture', icon: ScanLine },
  { zh: ['调色与效果', '用 HSL、RGB 曲线或 .cube LUT 调色，再加上转场、文字和贴纸。'], en: ['Color & effects', 'Grade with HSL, RGB curves, and .cube LUTs. Add transitions, titles, and stickers.'], path: 'color-effects', icon: SlidersHorizontal },
  { zh: ['音频', '加配乐、录旁白、做本地降噪，也可以自动踩点或手动打点。'], en: ['Audio', 'Add music or voiceover, reduce noise locally, and mark beats automatically or by hand.'], path: 'audio', icon: AudioLines },
  { zh: ['本地 AI', '识别字幕和歌词，找出去停顿、去口误的候选片段。'], en: ['Local AI', 'Generate captions and lyrics, then review suggested cuts for pauses and verbal slips.'], path: 'local-ai', icon: Sparkles },
  { zh: ['导出', '导出最高 4K 的 MP4 或 MOV，也可以单独保存音频和 SRT 字幕。'], en: ['Export', 'Render MP4 or MOV at up to 4K, or save audio and SRT captions on their own.'], path: 'export', icon: ArrowDownToLine },
]
const comparison = [
  { zh: ['账号', '打开即可剪辑，无需登录', '登录要求因服务而异'], en: ['Accounts', 'Start editing without an account', 'Sign-in requirements vary by service'] },
  { zh: ['素材与 AI', '素材存本机，AI 在本机推理', '服务端处理需要上传相关素材'], en: ['Media and AI', 'Media and AI processing stay on your device', 'Server-side processing requires uploading the relevant media'] },
  { zh: ['断网使用', '安装包和模型备齐后可离线剪辑、识别和导出', '依赖服务端的功能需要连网'], en: ['Offline use', 'Edit, transcribe, and export once the app and models are installed', 'Server-dependent features require a connection'] },
  { zh: ['成片', '导出不加水印', '水印规则取决于服务和套餐'], en: ['Exports', 'No added watermark', 'Watermark policies vary by service and plan'] },
]
const views = [
  { file: 'editor', zh: '剪辑', en: 'Timeline', altZh: '多轨草稿中的视频、音频与字幕', altEn: 'Video, audio and captions arranged on the editor timeline' },
  { file: 'effects', zh: '画面效果', en: 'Effects', altZh: '编辑器中的画面效果及预览', altEn: 'Picture effects and the preview in the editor' },
  { file: 'export', zh: '导出', en: 'Export', altZh: '带封面预览和编码设置的导出面板', altEn: 'Export panel with cover preview and encoder settings' },
]
const selected = ref(0)
const current = computed(() => views[selected.value])
const copy = computed(() => english.value ? {
  headline: ['Your timeline.', 'Your machine.'], intro: 'An open-source video editor for multitrack cuts, color and captions. Your footage stays on your device.',
  start: 'Make your first cut', install: 'Installation guide', preview: 'Explore the editor', guides: 'Editing guides',
  privacy: 'Working offline', comparison: 'Compare with online editors', topic: 'Feature', online: 'Online editors',
} : {
  headline: ['从第一刀，', '到最后一帧。'], intro: 'OneCut 是一款开源视频剪辑软件。多轨剪辑、调色和字幕识别，都在你的电脑上完成。',
  start: '剪出第一条视频', install: '安装指南', preview: '编辑器实景', guides: '剪辑指南',
  privacy: '离线剪辑', comparison: '与在线剪辑工具对照', topic: '项目', online: '在线剪辑工具',
})
const language = computed(() => english.value ? 'en' : 'zh')
</script>

<template>
  <div class="onecut-home">
    <section class="onecut-hero" aria-labelledby="onecut-title">
      <div class="onecut-shell hero-layout">
        <div class="onecut-hero-copy">
          <div class="wordmark"><img :src="withBase('/icon.png')" width="34" height="34" alt="">OneCut</div>
          <h1 id="onecut-title"><span v-for="line in copy.headline" :key="line">{{ line }}</span></h1>
          <p class="onecut-intro">{{ copy.intro }}</p>
          <div class="onecut-actions">
            <a class="onecut-button onecut-button-primary" :href="guide('first-video')">{{ copy.start }} <ArrowRight :size="17" /></a>
            <a class="onecut-button" :href="guide('install')">{{ copy.install }}</a>
          </div>
          <p class="onecut-platforms">macOS <span> / </span> Windows <span> / </span> Ubuntu</p>
        </div>
        <figure class="onecut-preview">
          <figcaption><span>{{ copy.preview }}</span><span class="frame-count">0{{ selected + 1 }} / 03</span></figcaption>
          <a class="preview-image" :href="withBase(`/images/onecut-${current.file}.webp`)">
            <img :src="withBase(`/images/onecut-${current.file}.webp`)" width="1160" height="700" fetchpriority="high" :alt="english ? current.altEn : current.altZh">
          </a>
          <div class="preview-tabs" role="group" :aria-label="copy.preview">
            <button v-for="(view, i) in views" :key="view.file" type="button" :aria-pressed="selected === i" @click="selected = i">{{ view[language] }}</button>
          </div>
        </figure>
      </div>
    </section>

    <section class="onecut-section onecut-shell" aria-labelledby="onecut-features">
      <h2 id="onecut-features">{{ copy.guides }}</h2>
      <div class="onecut-grid">
        <a v-for="feature in features" :key="feature.path" class="onecut-feature" :href="guide(feature.path)">
          <component :is="feature.icon" class="onecut-feature-icon" :size="23" aria-hidden="true" />
          <ArrowRight class="onecut-feature-arrow" :size="16" aria-hidden="true" />
          <h3>{{ feature[language][0] }}</h3>
          <p>{{ feature[language][1] }}</p>
        </a>
      </div>
    </section>

    <section class="onecut-local" aria-labelledby="onecut-why">
      <div class="onecut-section onecut-shell">
        <h2 id="onecut-why">{{ copy.privacy }}</h2>
        <details><summary>{{ copy.comparison }}</summary>
        <table class="onecut-comparison">

          <thead><tr><th scope="col">{{ copy.topic }}</th><th scope="col">OneCut</th><th scope="col">{{ copy.online }}</th></tr></thead>
          <tbody>
            <tr v-for="row in comparison" :key="row.en[0]">
              <th scope="row">{{ row[language][0] }}</th><td>{{ row[language][1] }}</td><td>{{ row[language][2] }}</td>
            </tr>
          </tbody>
        </table>
        </details>
      </div>
    </section>

    <div class="onecut-shell onecut-home-meta">
      <a :href="editUrl">{{ theme.editLink.text }}</a>
      <span v-if="updated">{{ theme.lastUpdated.text }} {{ updated }}</span>
    </div>
  </div>
</template>
