<template>
  <div v-if="current" class="ticker hidden min-w-0 flex-1 sm:block">
    <button
      type="button"
      class="rail group mx-auto flex w-full max-w-[45rem] items-center gap-2 overflow-hidden rounded-xl border border-primary-200/70 bg-gradient-to-r from-primary-50 to-white/80 px-2 py-1.5 text-left text-sm shadow-sm focus-visible:ring-inset dark:border-primary-800/70 dark:from-primary-950/60 dark:to-dark-800"
      :title="current.title"
      @click="emit('open', current)"
    >
      <span class="tag inline-flex h-7 shrink-0 items-center gap-1.5 rounded-lg bg-primary-700 px-2.5 text-xs font-semibold text-white">
        <Icon name="megaphone" size="xs" :stroke-width="2" aria-hidden="true" />
        <span>{{ t('announcements.title') }}</span>
      </span>
      <span ref="viewport" class="relative min-w-0 flex-1 overflow-hidden">
        <Transition name="slide" type="transition">
          <span
            :key="current.id"
            ref="line"
            class="block w-max whitespace-nowrap motion-reduce:max-w-full motion-reduce:truncate"
            :class="{ moving: items.length > 1 || overflow > 0, single: items.length === 1, paused: visibility !== 'visible' }"
            :style="{ '--distance': -overflow + 'px', '--duration': Math.max(6, overflow / 32) + 's' }"
            @animationend="next"
          >
            <span class="subject font-semibold text-gray-900 group-hover:text-primary-700 dark:text-dark-100 dark:group-hover:text-primary-300">{{ current.title }}</span>
            <span v-if="summary" class="summary ml-2 border-l border-primary-200 pl-2 text-gray-600 dark:border-primary-700 dark:text-dark-300">{{ summary }}</span>
          </span>
        </Transition>
      </span>
    </button>
  </div>
</template>

<script setup lang="ts">
/**
 * [INPUT]: 依赖 useAnnouncementStore.headerAnnouncements 与 @vueuse/core（零重型 Markdown 解析包依赖）
 * [OUTPUT]: 渲染顶栏自适应跑马灯公告条，纯文本安全提取首行摘要并在到期时刻或减弱动画模式下自动轮播/下架
 * [POS]: components/common 的顶栏轮播组件，与 AppHeader / AnnouncementBell 协同联动
 * [PROTOCOL]: Update this header on change, then check GEMINI.md
 */
import { computed, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useDocumentVisibility, useElementSize, usePreferredReducedMotion } from '@vueuse/core'
import Icon from '@/components/icons/Icon.vue'
import { useAnnouncementStore } from '@/stores/announcements'
import type { UserAnnouncement } from '@/types'

const emit = defineEmits<{ open: [announcement: UserAnnouncement] }>()
const { t } = useI18n()
const store = useAnnouncementStore()
const visibility = useDocumentVisibility()
const reducedMotion = usePreferredReducedMotion()
const viewport = ref<HTMLElement>()
const line = ref<HTMLElement>()
const { width: available } = useElementSize(viewport)
const { width: required } = useElementSize(line)
const overflow = computed(() => Math.max(0, required.value - available.value))

// ============================================================================
// 轮播索引、轻量 Markdown 语法剥离摘要与到期自动摘除定时器
// ============================================================================

function stripInlineMarkdown(raw: string): string {
  return raw
    .replace(/<(script|style|iframe|object|embed|noscript)\b[^>]*>[\s\S]*?<\/\1>/gi, ' ')
    .replace(/<!--[\s\S]*?-->/g, ' ')
    .replace(/!\[([^\]]*)\]\([^)]*\)/g, '$1')
    .replace(/\[([^\]]+)\]\([^)]*\)/g, '$1')
    .replace(/<[^>]+>/g, ' ')
    .replace(/[`*_~>#]+/g, ' ')
    .replace(/^\s*[-+*]\s+/, '')
    .replace(/\s+/g, ' ')
    .trim()
}

const index = ref(0)
const items = ref<UserAnnouncement[]>([])
const current = computed(() => items.value[index.value])
const summary = computed(() => {
  const firstLine = current.value?.content.trim().split('\n', 1)[0]
  if (!firstLine) return ''
  const text = stripInlineMarkdown(firstLine)
  if (!text || text === current.value?.title) return ''
  const chars = Array.from(text)
  return chars.length > 36 ? chars.slice(0, 36).join('') + '…' : text
})

watch([() => store.headerAnnouncements, visibility, reducedMotion], ([announcements, vis, motion], _, onCleanup) => {
  let expiryTimer: ReturnType<typeof setTimeout> | undefined
  let rotateTimer: ReturnType<typeof setInterval> | undefined
  function refresh() {
    const now = Date.now()
    items.value = announcements.filter(a => !a.ends_at || Date.parse(a.ends_at) > now)
    if (index.value >= items.value.length) index.value = 0
    const end = Math.min(...items.value.map(a => a.ends_at ? Date.parse(a.ends_at) : Infinity))
    if (Number.isFinite(end)) expiryTimer = setTimeout(refresh, Math.min(end - now, 2_147_483_647))
  }
  refresh()
  if (motion === 'reduce' && vis === 'visible' && items.value.length > 1) {
    rotateTimer = setInterval(next, 5000)
  }
  onCleanup(() => {
    if (expiryTimer !== undefined) clearTimeout(expiryTimer)
    if (rotateTimer !== undefined) clearInterval(rotateTimer)
  })
}, { immediate: true })

function next() {
  if (items.value.length > 1) index.value = (index.value + 1) % items.value.length
}
</script>

<style scoped>
.ticker { container-type: inline-size; }
@container (min-width: 24rem) {
  .ticker .rail { width: calc(100% - 1.5rem); }
}
@container (max-width: 16rem) {
  .summary { display: none; }
}
@container (max-width: 14rem) {
  .tag { padding: .4rem; }
  .tag span { display: none; }
}
@container (max-width: 9rem) {
  .rail { display: none; }
}
@media (prefers-reduced-motion: no-preference) {
  .moving { animation: pan var(--duration) linear forwards; }
  .moving.single { animation-iteration-count: infinite; }
  .rail:hover .moving, .rail:focus-visible .moving, .paused { animation-play-state: paused; }
  @keyframes pan {
    0%, 16% { transform: translateX(0); }
    84%, 100% { transform: translateX(var(--distance)); }
  }

  .slide-enter-active, .slide-leave-active { transition: translate .22s ease, opacity .22s ease; }
  .slide-leave-active { position: absolute; top: 0; }
  .slide-enter-from { translate: 0 100%; opacity: 0; }
  .slide-leave-to { translate: 0 -100%; opacity: 0; }
}
</style>
