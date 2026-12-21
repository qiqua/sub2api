<template>
  <Teleport to="body">
    <div
      role="dialog"
      aria-modal="true"
      class="fixed inset-0 z-50 flex items-center justify-center bg-black/65 p-3 backdrop-blur-sm sm:p-6"
      @click.self="emit('close')"
    >
      <div
        class="flex h-[90vh] w-full max-w-6xl flex-col overflow-hidden rounded-2xl border border-gray-200 bg-white shadow-2xl dark:border-dark-700 dark:bg-dark-900"
      >
        <!-- 顶部工具栏 -->
        <div
          class="flex flex-wrap items-center justify-between gap-2 border-b border-gray-200 bg-gray-50/80 px-4 py-2.5 dark:border-dark-700 dark:bg-dark-800/80"
        >
          <div class="flex items-center gap-2">
            <span
              class="inline-flex items-center rounded-md bg-primary-500/10 px-2 py-0.5 font-mono text-xs font-semibold uppercase text-primary-600 dark:text-primary-400"
            >
              {{ normalizedLang }}
            </span>
            <h3 class="text-sm font-semibold text-gray-900 dark:text-white">
              {{ t('chatStudio.preview.title') }}
            </h3>
            <span class="hidden text-xs text-gray-500 dark:text-dark-400 sm:inline">
              {{ isMermaid ? t('chatStudio.preview.mermaidNotice') : t('chatStudio.preview.sandboxNotice') }}
            </span>
          </div>

          <div class="flex flex-wrap items-center gap-1.5">
            <!-- 桌面 / 手机视口切换（HTML/SVG 沙箱模式可用） -->
            <div
              v-if="!isMermaid"
              class="inline-flex rounded-lg border border-gray-200 bg-white p-0.5 text-xs dark:border-dark-600 dark:bg-dark-800"
            >
              <button
                type="button"
                class="rounded-md px-2.5 py-1 font-medium transition"
                :class="
                  viewport === 'desktop'
                    ? 'bg-primary-600 text-white'
                    : 'text-gray-600 hover:text-gray-900 dark:text-dark-300 dark:hover:text-white'
                "
                @click="viewport = 'desktop'"
              >
                {{ t('chatStudio.preview.desktop') }}
              </button>
              <button
                type="button"
                class="rounded-md px-2.5 py-1 font-medium transition"
                :class="
                  viewport === 'mobile'
                    ? 'bg-primary-600 text-white'
                    : 'text-gray-600 hover:text-gray-900 dark:text-dark-300 dark:hover:text-white'
                "
                @click="viewport = 'mobile'"
              >
                {{ t('chatStudio.preview.mobile') }}
              </button>
            </div>

            <!-- 画布深浅底色 -->
            <button
              type="button"
              class="inline-flex items-center gap-1 rounded-lg border border-gray-200 bg-white px-2.5 py-1.5 text-xs font-medium text-gray-700 transition hover:bg-gray-50 dark:border-dark-600 dark:bg-dark-800 dark:text-dark-200 dark:hover:bg-dark-700"
              @click="darkCanvas = !darkCanvas"
            >
              <Icon :name="darkCanvas ? 'sun' : 'moon'" size="xs" />
              {{ darkCanvas ? t('chatStudio.preview.lightCanvas') : t('chatStudio.preview.darkCanvas') }}
            </button>

            <!-- 复制源码 -->
            <button
              type="button"
              class="inline-flex items-center gap-1 rounded-lg border border-gray-200 bg-white px-2.5 py-1.5 text-xs font-medium text-gray-700 transition hover:bg-gray-50 dark:border-dark-600 dark:bg-dark-800 dark:text-dark-200 dark:hover:bg-dark-700"
              @click="handleCopy"
            >
              <Icon :name="copied ? 'check' : 'copy'" size="xs" />
              {{ copied ? t('common.copied') : t('chatStudio.preview.copySource') }}
            </button>

            <!-- 下载文件 -->
            <button
              type="button"
              class="inline-flex items-center gap-1 rounded-lg bg-primary-600 px-2.5 py-1.5 text-xs font-medium text-white transition hover:bg-primary-500"
              @click="handleDownload"
            >
              <Icon name="download" size="xs" />
              {{ t('chatStudio.preview.download') }}
            </button>

            <!-- 关闭弹窗 -->
            <button
              type="button"
              class="inline-flex items-center justify-center rounded-lg p-1.5 text-gray-500 transition hover:bg-gray-200/70 hover:text-gray-900 dark:text-dark-300 dark:hover:bg-dark-700 dark:hover:text-white"
              :title="t('common.close')"
              @click="emit('close')"
            >
              <Icon name="x" size="sm" />
            </button>
          </div>
        </div>

        <!-- 主体预览画布 -->
        <div
          class="flex min-h-0 flex-1 items-center justify-center overflow-auto p-4 transition-colors"
          :class="darkCanvas ? 'bg-[#0b1120]' : 'bg-gray-100/80 dark:bg-dark-950'"
        >
          <!-- Mermaid 结构化大纲与源码检视（零额外运行时依赖） -->
          <div
            v-if="isMermaid"
            class="flex h-full w-full max-w-4xl flex-col gap-4 overflow-auto rounded-xl border border-gray-200 bg-white p-5 shadow-sm dark:border-dark-700 dark:bg-dark-900"
          >
            <div v-if="mermaidSteps.length > 0" class="space-y-2">
              <div class="text-xs font-semibold uppercase tracking-wider text-gray-500 dark:text-dark-400">
                {{ t('chatStudio.preview.mermaidRelations') }}
              </div>
              <div class="grid grid-cols-1 gap-2 sm:grid-cols-2">
                <div
                  v-for="(step, idx) in mermaidSteps"
                  :key="idx"
                  class="flex items-center gap-2 rounded-lg border border-gray-200 bg-gray-50 px-3 py-2 text-xs text-gray-800 dark:border-dark-700 dark:bg-dark-800 dark:text-dark-100"
                >
                  <span class="font-mono text-[11px] text-primary-600 dark:text-primary-400">#{{ idx + 1 }}</span>
                  <span class="truncate font-medium">{{ step }}</span>
                </div>
              </div>
            </div>

            <div class="flex min-h-0 flex-1 flex-col">
              <div class="mb-1.5 text-xs font-semibold uppercase tracking-wider text-gray-500 dark:text-dark-400">
                Mermaid DSL
              </div>
              <pre
                class="min-h-0 flex-1 overflow-auto rounded-xl border border-gray-800 bg-[#0d1117] p-4 font-mono text-xs leading-relaxed text-gray-100"
              ><code>{{ code }}</code></pre>
            </div>
          </div>

          <!-- 隔离沙箱 iframe（显式省略 allow-same-origin，隔绝宿主 Cookie 与 localStorage） -->
          <div
            v-else
            class="h-full overflow-hidden rounded-xl border border-gray-300 bg-white shadow-lg transition-all dark:border-dark-700"
            :class="viewport === 'mobile' ? 'w-[390px] max-w-full' : 'w-full'"
          >
            <iframe
              :title="t('chatStudio.preview.title')"
              sandbox="allow-scripts allow-forms allow-modals allow-pointer-lock"
              referrerpolicy="no-referrer"
              :srcdoc="iframeSrcDoc"
              class="h-full w-full border-0 bg-white"
            />
          </div>
        </div>
      </div>
    </div>
  </Teleport>
</template>

<script setup lang="ts">
/**
 * [INPUT]: 接收代码块源码 code 与语言标识 lang，依赖 file-saver 与 Icon 组件
 * [OUTPUT]: 渲染隔离沙箱 HTML/SVG 实时预览弹窗与 Mermaid 结构检视器，对外触发 close 事件
 * [POS]: views/user/chat 的富制品预览弹窗组件，被 ChatView 挂载调用
 * [PROTOCOL]: Update this header on change, then check GEMINI.md
 */
import { computed, onMounted, onUnmounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { saveAs } from 'file-saver'
import Icon from '@/components/icons/Icon.vue'

const props = defineProps<{
  code: string
  lang: string
}>()

const emit = defineEmits<{
  close: []
}>()

const { t } = useI18n()
const viewport = ref<'desktop' | 'mobile'>('desktop')
const darkCanvas = ref(typeof document !== 'undefined' && document.documentElement.classList.contains('dark'))
const copied = ref(false)

const normalizedLang = computed(() => (props.lang || 'html').trim().toLowerCase())
const isMermaid = computed(() => normalizedLang.value === 'mermaid')

const mermaidSteps = computed(() => {
  if (!isMermaid.value) return []
  return props.code
    .split(/\r?\n/)
    .map((l) => l.trim())
    .filter(
      (l) =>
        l &&
        !l.startsWith('%%') &&
        !/^(graph|flowchart|sequenceDiagram|classDiagram|stateDiagram|erDiagram|subgraph|end)\b/i.test(l)
    )
    .slice(0, 24)
})

const iframeSrcDoc = computed(() => {
  const raw = props.code || ''
  if (normalizedLang.value === 'svg') {
    const bg = darkCanvas.value ? '#0f172a' : '#ffffff'
    const fg = darkCanvas.value ? '#f8fafc' : '#0f172a'
    return `<!DOCTYPE html><html><head><meta charset="utf-8"><style>html,body{margin:0;height:100%;display:flex;align-items:center;justify-content:center;background:${bg};color:${fg};overflow:auto}svg{max-width:96%;max-height:96%;height:auto}</style></head><body>${raw}</body></html>`
  }
  if (/<!doctype\s+html|<html[\s>]/i.test(raw)) {
    return raw
  }
  const bg = darkCanvas.value ? '#0f172a' : '#ffffff'
  const fg = darkCanvas.value ? '#f8fafc' : '#0f172a'
  return `<!DOCTYPE html><html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><style>body{margin:0;padding:16px;font-family:system-ui,-apple-system,sans-serif;background:${bg};color:${fg}}</style></head><body>${raw}</body></html>`
})

let copyTimer: number | null = null

async function handleCopy() {
  try {
    await navigator.clipboard.writeText(props.code)
    copied.value = true
    if (copyTimer !== null) window.clearTimeout(copyTimer)
    copyTimer = window.setTimeout(() => {
      copied.value = false
      copyTimer = null
    }, 1600)
  } catch {
    copied.value = false
  }
}

function handleDownload() {
  const ext = normalizedLang.value === 'svg' ? 'svg' : isMermaid.value ? 'mmd' : 'html'
  const mime =
    ext === 'svg' ? 'image/svg+xml;charset=utf-8' : ext === 'mmd' ? 'text/plain;charset=utf-8' : 'text/html;charset=utf-8'
  const blob = new Blob([props.code], { type: mime })
  saveAs(blob, `artifact-${Date.now()}.${ext}`)
}

function onKeydown(e: KeyboardEvent) {
  if (e.key === 'Escape') {
    emit('close')
  }
}

onMounted(() => window.addEventListener('keydown', onKeydown))
onUnmounted(() => window.removeEventListener('keydown', onKeydown))
</script>
