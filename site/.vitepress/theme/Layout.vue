<script setup lang="ts">
import { Languages } from 'lucide-vue-next'
import { useData, withBase } from 'vitepress'
import DefaultTheme from 'vitepress/theme'
import { computed, onMounted, ref } from 'vue'

const { page, hash, localeIndex, theme } = useData()
const english = computed(() => localeIndex.value === 'en')
const mounted = ref(false)
onMounted(() => { mounted.value = true })

const translation = computed(() => {
  const localizedPath = page.value.isNotFound ? 'index.md' : page.value.relativePath
  const path = (english.value ? localizedPath.replace(/^en\//, '') : localizedPath)
    .replace(/(^|\/)index\.md$/, '$1')
    .replace(/\.md$/, '.html')
  const anchor = mounted.value && !page.value.isNotFound ? hash.value : ''
  return withBase(`${english.value ? '/' : '/en/'}${path}${anchor}`)
})
</script>

<template>
  <DefaultTheme.Layout>
    <template #nav-bar-content-after>
      <a class="onecut-language" :href="translation" :hreflang="english ? 'zh-CN' : 'en'"
        :lang="english ? 'zh-CN' : 'en'" :title="theme.langMenuLabel" translate="no">
        <Languages :size="16" aria-hidden="true" />
        {{ english ? '简体中文' : 'English' }}
      </a>
    </template>
  </DefaultTheme.Layout>
</template>
