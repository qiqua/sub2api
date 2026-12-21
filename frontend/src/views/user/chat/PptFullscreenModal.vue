<template>
  <Teleport to="body">
    <div
      role="dialog"
      aria-modal="true"
      class="fixed inset-0 z-50 flex flex-col items-center justify-center bg-black/95 p-4 sm:p-10"
    >
      <div class="mb-3 flex w-full max-w-6xl items-center justify-between text-xs text-gray-300">
        <span>{{ deckTitle }} ({{ currentIndex + 1 }} / {{ slideCount }})</span>
        <div class="flex items-center gap-2">
          <button
            type="button"
            :disabled="currentIndex <= 0"
            class="rounded-lg bg-white/10 px-2.5 py-1 hover:bg-white/20 disabled:opacity-40"
            @click="emit('prev')"
          >
            ←
          </button>
          <button
            type="button"
            :disabled="currentIndex >= slideCount - 1"
            class="rounded-lg bg-white/10 px-2.5 py-1 hover:bg-white/20 disabled:opacity-40"
            @click="emit('next')"
          >
            →
          </button>
          <button
            type="button"
            class="rounded-lg bg-white/15 px-3 py-1 font-medium text-white hover:bg-white/25"
            @click="emit('close')"
          >
            ESC · {{ t('common.close') }}
          </button>
        </div>
      </div>

      <div
        class="aspect-video w-full max-w-6xl overflow-hidden rounded-2xl shadow-2xl"
        :style="slideContainerStyle"
      >
        <div class="flex h-full items-center justify-between gap-8 overflow-y-auto p-10 sm:p-16">
          <div class="min-w-0 flex-1">
            <h2
              class="text-2xl font-extrabold sm:text-5xl"
              :style="{
                color:
                  slide.layout === 'cover' || slide.layout === 'closing'
                    ? themeSpec.coverText
                    : themeSpec.text
              }"
            >
              {{ slide.title }}
            </h2>
            <p
              v-if="slide.subtitle || (slide.layout === 'cover' && deckSubtitle)"
              class="mt-3 text-base sm:text-2xl"
              :style="{
                color:
                  slide.layout === 'cover' || slide.layout === 'closing'
                    ? themeSpec.coverMuted
                    : themeSpec.muted
              }"
            >
              {{ slide.subtitle || deckSubtitle }}
            </p>

            <div v-if="slide.layout === 'two-column'" class="mt-8 grid grid-cols-1 gap-6 sm:grid-cols-2">
              <div
                class="rounded-2xl border p-6"
                :style="{ backgroundColor: themeSpec.cardBg, borderColor: themeSpec.border }"
              >
                <div class="mb-3 text-base font-bold sm:text-xl" :style="{ color: themeSpec.accent }">
                  {{ slide.leftTitle || '01' }}
                </div>
                <ul class="space-y-2.5 text-sm sm:text-xl" :style="{ color: themeSpec.text }">
                  <li v-for="(b, bi) in slide.leftBullets || []" :key="bi" class="flex items-start gap-2.5">
                    <span :style="{ color: themeSpec.accent }">•</span>
                    <span>{{ b }}</span>
                  </li>
                </ul>
              </div>
              <div
                class="rounded-2xl border p-6"
                :style="{ backgroundColor: themeSpec.cardBg, borderColor: themeSpec.border }"
              >
                <div class="mb-3 text-base font-bold sm:text-xl" :style="{ color: themeSpec.accent }">
                  {{ slide.rightTitle || '02' }}
                </div>
                <ul class="space-y-2.5 text-sm sm:text-xl" :style="{ color: themeSpec.text }">
                  <li v-for="(b, bi) in slide.rightBullets || []" :key="bi" class="flex items-start gap-2.5">
                    <span :style="{ color: themeSpec.accent }">•</span>
                    <span>{{ b }}</span>
                  </li>
                </ul>
              </div>
            </div>

            <div v-else-if="slide.layout === 'metrics' && slide.metrics?.length" class="mt-8 space-y-6">
              <div class="grid grid-cols-2 gap-4 sm:grid-cols-4">
                <div
                  v-for="(m, mi) in slide.metrics.slice(0, 4)"
                  :key="mi"
                  class="rounded-2xl border p-5"
                  :style="{ backgroundColor: themeSpec.cardBg, borderColor: themeSpec.border }"
                >
                  <div class="text-2xl font-extrabold sm:text-4xl" :style="{ color: themeSpec.accent }">
                    {{ m.value }}
                  </div>
                  <div class="mt-2 text-sm font-semibold sm:text-lg" :style="{ color: themeSpec.text }">
                    {{ m.label }}
                  </div>
                  <div v-if="m.desc" class="mt-1 text-xs sm:text-sm" :style="{ color: themeSpec.muted }">
                    {{ m.desc }}
                  </div>
                </div>
              </div>
              <ul
                v-if="slide.bullets?.length"
                class="space-y-2.5 text-base sm:text-2xl"
                :style="{ color: themeSpec.text }"
              >
                <li v-for="(b, bi) in slide.bullets" :key="bi" class="flex items-start gap-3">
                  <span :style="{ color: themeSpec.accent }">•</span>
                  <span>{{ b }}</span>
                </li>
              </ul>
            </div>

            <ul
              v-else-if="slide.bullets?.length"
              class="mt-6 space-y-3 text-base sm:text-2xl"
              :style="{
                color:
                  slide.layout === 'cover' || slide.layout === 'closing'
                    ? themeSpec.coverText
                    : themeSpec.text
              }"
            >
              <li v-for="(b, bi) in slide.bullets" :key="bi" class="flex items-start gap-3">
                <span :style="{ color: themeSpec.accent }">•</span>
                <span>{{ b }}</span>
              </li>
            </ul>
          </div>

          <div
            v-if="slide.imageDataUrl && slide.layout !== 'two-column' && slide.layout !== 'metrics'"
            class="hidden w-2/5 shrink-0 sm:block"
          >
            <img :src="slide.imageDataUrl" alt="" class="max-h-[60vh] w-full rounded-2xl object-cover shadow-2xl" />
          </div>
        </div>
      </div>
    </div>
  </Teleport>
</template>

<script setup lang="ts">
/**
 * [INPUT]: 接收当前幻灯片 slide、页码索引、主题色板 themeSpec 与画布样式
 * [OUTPUT]: 渲染 16:9 全屏路演遮罩（覆盖全部六种版式与侧栏配图），支持键盘左右翻页与 ESC 退出
 * [POS]: views/user/chat 的按需异步路演组件，由 PptPreviewCard 在全屏播放时挂载
 * [PROTOCOL]: Update this header on change, then check GEMINI.md
 */
import { onMounted, onUnmounted } from 'vue'
import { useI18n } from 'vue-i18n'
import type { PptSlide, PptThemeSpec } from './types'

defineProps<{
  deckTitle: string
  deckSubtitle?: string
  slide: PptSlide
  currentIndex: number
  slideCount: number
  themeSpec: PptThemeSpec
  slideContainerStyle: Record<string, string>
}>()

const emit = defineEmits<{
  prev: []
  next: []
  close: []
}>()

const { t } = useI18n()

function onKeydown(e: KeyboardEvent) {
  if (e.key === 'Escape') emit('close')
  else if (e.key === 'ArrowRight' || e.key === ' ') {
    e.preventDefault()
    emit('next')
  } else if (e.key === 'ArrowLeft') {
    e.preventDefault()
    emit('prev')
  }
}

onMounted(() => window.addEventListener('keydown', onKeydown))
onUnmounted(() => window.removeEventListener('keydown', onKeydown))
</script>
