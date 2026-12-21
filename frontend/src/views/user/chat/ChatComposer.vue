<template>
  <div class="shrink-0 border-t border-gray-200 bg-white/95 px-3 py-3 dark:border-dark-700 dark:bg-dark-900/95 sm:px-6">
    <div class="mx-auto max-w-4xl">
      <!-- 单轮工具覆盖提示横幅（在对话模式下临时生图或根据上下文一键出 PPT） -->
      <div
        v-if="mode === 'chat' && toolOverride"
        class="mb-2 flex items-center justify-between gap-2 rounded-xl border border-primary-200 bg-primary-50/70 px-3 py-1.5 text-xs text-primary-700 dark:border-primary-900/50 dark:bg-primary-950/30 dark:text-primary-300"
      >
        <div class="flex items-center gap-1.5 font-medium">
          <Icon :name="toolOverride === 'image' ? 'image' : 'sparkles'" size="xs" />
          <span>
            {{
              toolOverride === 'image'
                ? t('chatStudio.composer.overrideImageBanner')
                : t('chatStudio.composer.overridePptBanner')
            }}
          </span>
        </div>
        <button
          type="button"
          class="rounded p-0.5 hover:bg-primary-200/50 dark:hover:bg-primary-900/50"
          @click="emit('update:toolOverride', null)"
        >
          <Icon name="x" size="xs" />
        </button>
      </div>

      <!-- 文件解析加载或错误提示 -->
      <div v-if="parsingFiles" class="mb-2 flex items-center gap-2 text-xs text-primary-600 dark:text-primary-400">
        <span class="h-2 w-2 animate-ping rounded-full bg-primary-500" />
        <span>{{ t('chatStudio.composer.parsingFiles') }}</span>
      </div>
      <div v-if="parseError" class="mb-2 text-xs text-red-600 dark:text-red-400">
        {{ parseError }}
      </div>

      <!-- 待发送附件预览条 -->
      <div v-if="attachments.length > 0" class="mb-2 flex flex-wrap gap-2">
        <div
          v-for="att in attachments"
          :key="att.id"
          class="group relative flex items-center gap-2 rounded-xl border border-gray-200 bg-gray-50 px-2.5 py-1.5 text-xs dark:border-dark-700 dark:bg-dark-800"
        >
          <img
            v-if="isImageAttachment(att)"
            :src="att.dataUrl"
            :alt="att.name"
            class="h-9 w-9 rounded-lg object-cover"
          />
          <Icon v-else name="document" size="sm" class="text-primary-500" />
          <div class="min-w-0">
            <div class="max-w-[160px] truncate font-medium text-gray-800 dark:text-dark-100">
              {{ att.name }}
            </div>
            <div class="text-[10px] text-gray-400 dark:text-dark-400">
              {{ attachmentMeta(att) }}
            </div>
          </div>
          <button
            type="button"
            class="ml-1 rounded-full p-0.5 text-gray-400 hover:bg-gray-200 hover:text-gray-700 dark:hover:bg-dark-700 dark:hover:text-white"
            @click="emit('removeAttachment', att.id)"
          >
            <Icon name="x" size="xs" />
          </button>
        </div>
      </div>

      <!-- 输入框主体卡片 -->
      <div
        class="rounded-2xl border border-gray-200 bg-gray-50/70 p-2.5 shadow-xs transition focus-within:border-primary-500 focus-within:bg-white dark:border-dark-700 dark:bg-dark-800/80 dark:focus-within:border-primary-500 dark:focus-within:bg-dark-800"
      >
        <textarea
          ref="textareaRef"
          :value="modelValue"
          :placeholder="placeholderText"
          :disabled="disabled"
          rows="2"
          class="max-h-44 w-full resize-none bg-transparent px-1.5 py-1 text-sm leading-relaxed text-gray-900 placeholder-gray-400 focus:outline-none disabled:opacity-50 dark:text-white dark:placeholder-dark-400"
          @input="handleInput"
          @keydown="handleKeydown"
          @paste="handlePaste"
        />

        <!-- 底部参数与动作栏 -->
        <div class="mt-1.5 flex flex-wrap items-center justify-between gap-2 pt-1">
          <div class="flex flex-wrap items-center gap-1.5">
            <!-- 上传附件 -->
            <input
              ref="fileInputRef"
              type="file"
              multiple
              :accept="ACCEPTED_FILE_EXTENSIONS"
              class="hidden"
              @change="handleFileSelect"
            />
            <button
              type="button"
              :disabled="disabled || generating"
              class="inline-flex items-center gap-1 rounded-lg border border-gray-200 bg-white px-2.5 py-1 text-xs font-medium text-gray-700 transition hover:bg-gray-100 disabled:opacity-50 dark:border-dark-600 dark:bg-dark-700 dark:text-dark-200 dark:hover:bg-dark-600"
              :title="t('chatStudio.composer.attachHint')"
              @click="fileInputRef?.click()"
            >
              <Icon name="upload" size="xs" />
              <span class="hidden sm:inline">{{ t('chatStudio.composer.attach') }}</span>
            </button>

            <!-- 系统提示词抽屉开关（对话模式可用） -->
            <button
              v-if="effectiveMode === 'chat'"
              type="button"
              class="inline-flex items-center gap-1 rounded-lg border px-2.5 py-1 text-xs font-medium transition"
              :class="
                systemPromptActive
                  ? 'border-primary-400 bg-primary-500/10 text-primary-700 dark:text-primary-300'
                  : 'border-gray-200 bg-white text-gray-600 hover:bg-gray-100 dark:border-dark-600 dark:bg-dark-700 dark:text-dark-300'
              "
              @click="emit('toggleSystemPrompt')"
            >
              <Icon name="cog" size="xs" />
              <span class="hidden sm:inline">{{ t('chatStudio.composer.systemPrompt') }}</span>
            </button>

            <!-- 对话模式专属参数：思考力度 + 单轮生图 / 单轮出 PPT 快捷胶囊 -->
            <template v-if="mode === 'chat' && !toolOverride">
              <select
                :value="reasoningEffort"
                class="rounded-lg border border-gray-200 bg-white px-2 py-1 text-xs text-gray-700 focus:border-primary-500 focus:outline-none dark:border-dark-600 dark:bg-dark-700 dark:text-dark-200"
                @change="emit('update:reasoningEffort', ($event.target as HTMLSelectElement).value as EffortLevel)"
              >
                <option value="">{{ t('chatStudio.composer.effortAuto') }}</option>
                <option value="low">{{ t('chatStudio.composer.effortLow') }}</option>
                <option value="medium">{{ t('chatStudio.composer.effortMedium') }}</option>
                <option value="high">{{ t('chatStudio.composer.effortHigh') }}</option>
              </select>

              <button
                v-if="hasImageModels"
                type="button"
                class="inline-flex items-center gap-1 rounded-lg border border-gray-200 bg-white px-2 py-1 text-xs text-gray-600 transition hover:border-purple-400 hover:text-purple-600 dark:border-dark-600 dark:bg-dark-700 dark:text-dark-300"
                @click="emit('update:toolOverride', 'image')"
              >
                <Icon name="image" size="xs" />
                <span>{{ t('chatStudio.composer.quickImage') }}</span>
              </button>

              <button
                type="button"
                class="inline-flex items-center gap-1 rounded-lg border border-gray-200 bg-white px-2 py-1 text-xs text-gray-600 transition hover:border-amber-400 hover:text-amber-600 dark:border-dark-600 dark:bg-dark-700 dark:text-dark-300"
                @click="emit('update:toolOverride', 'ppt')"
              >
                <Icon name="sparkles" size="xs" />
                <span>{{ t('chatStudio.composer.quickPpt') }}</span>
              </button>
            </template>

            <!-- 生图模式专属参数：画幅比例与清晰度 -->
            <template v-if="effectiveMode === 'image'">
              <select
                :value="imageSize"
                class="rounded-lg border border-gray-200 bg-white px-2 py-1 text-xs text-gray-700 focus:border-primary-500 focus:outline-none dark:border-dark-600 dark:bg-dark-700 dark:text-dark-200"
                @change="emit('update:imageSize', ($event.target as HTMLSelectElement).value as ImageSize)"
              >
                <option value="1024x1024">1:1 (1024×1024)</option>
                <option value="1536x1024">3:2 (1536×1024)</option>
                <option value="1024x1536">2:3 (1024×1536)</option>
              </select>

              <select
                :value="imageQuality"
                class="rounded-lg border border-gray-200 bg-white px-2 py-1 text-xs text-gray-700 focus:border-primary-500 focus:outline-none dark:border-dark-600 dark:bg-dark-700 dark:text-dark-200"
                @change="emit('update:imageQuality', ($event.target as HTMLSelectElement).value as ImageQuality)"
              >
                <option value="medium">{{ t('chatStudio.composer.qualityMedium') }}</option>
                <option value="high">{{ t('chatStudio.composer.qualityHigh') }}</option>
              </select>
            </template>

            <!-- PPT 模式专属参数：配色主题与自动 AI 配图 -->
            <template v-if="effectiveMode === 'ppt'">
              <select
                :value="pptTheme"
                class="rounded-lg border border-gray-200 bg-white px-2 py-1 text-xs text-gray-700 focus:border-primary-500 focus:outline-none dark:border-dark-600 dark:bg-dark-700 dark:text-dark-200"
                @change="emit('update:pptTheme', ($event.target as HTMLSelectElement).value as PptThemeId)"
              >
                <option v-for="th in themeOptions" :key="th.id" :value="th.id">
                  {{ isEn ? th.nameEn : th.nameZh }}
                </option>
              </select>

              <label
                v-if="hasImageModels"
                class="inline-flex cursor-pointer items-center gap-1.5 rounded-lg border border-gray-200 bg-white px-2.5 py-1 text-xs text-gray-700 dark:border-dark-600 dark:bg-dark-700 dark:text-dark-200"
              >
                <input
                  type="checkbox"
                  :checked="pptAutoIllustrate"
                  class="rounded border-gray-300 text-primary-600 focus:ring-primary-500"
                  @change="emit('update:pptAutoIllustrate', ($event.target as HTMLInputElement).checked)"
                />
                <span>{{ t('chatStudio.composer.autoIllustrate') }}</span>
              </label>
            </template>
          </div>

          <!-- 发送 / 停止生成按钮 -->
          <div>
            <button
              v-if="generating"
              type="button"
              class="inline-flex items-center gap-1.5 rounded-xl bg-red-600 px-3.5 py-1.5 text-xs font-semibold text-white shadow-xs transition hover:bg-red-500"
              @click="emit('stop')"
            >
              <Icon name="x" size="xs" />
              {{ t('chatStudio.composer.stop') }}
            </button>
            <button
              v-else
              type="button"
              :disabled="disabled || (!modelValue.trim() && attachments.length === 0)"
              class="inline-flex items-center gap-1.5 rounded-xl bg-primary-600 px-4 py-1.5 text-xs font-semibold text-white shadow-xs transition hover:bg-primary-500 disabled:cursor-not-allowed disabled:opacity-45"
              @click="emit('send')"
            >
              <Icon name="arrowUp" size="xs" />
              {{ t('chatStudio.composer.send') }}
            </button>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
/**
 * [INPUT]: 接收输入文本、模式、单轮工具覆盖、待发附件与推理/画幅/PPT 参数
 * [OUTPUT]: 渲染自适应多模态输入台，支持粘贴截图、拖拽/选择文件、Enter 发送与参数切换
 * [POS]: views/user/chat 的底部交互控制中枢，由 ChatView 驱动
 * [PROTOCOL]: Update this header on change, then check GEMINI.md
 */
import { computed, nextTick, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import { ACCEPTED_FILE_EXTENSIONS, formatFileSize, isImageAttachment } from './fileParser'
import {
  PPT_THEMES,
  type ChatAttachment,
  type ChatMode,
  type EffortLevel,
  type ImageQuality,
  type ImageSize,
  type PptThemeId,
  type ToolOverrideMode
} from './types'

const props = defineProps<{
  modelValue: string
  mode: ChatMode
  toolOverride: ToolOverrideMode
  attachments: ChatAttachment[]
  parsingFiles: boolean
  parseError: string
  generating: boolean
  disabled: boolean
  reasoningEffort: EffortLevel
  imageSize: ImageSize
  imageQuality: ImageQuality
  pptTheme: PptThemeId
  pptAutoIllustrate: boolean
  hasImageModels: boolean
  systemPromptActive: boolean
}>()

const emit = defineEmits<{
  'update:modelValue': [val: string]
  'update:toolOverride': [val: ToolOverrideMode]
  'update:reasoningEffort': [val: EffortLevel]
  'update:imageSize': [val: ImageSize]
  'update:imageQuality': [val: ImageQuality]
  'update:pptTheme': [val: PptThemeId]
  'update:pptAutoIllustrate': [val: boolean]
  addFiles: [files: File[]]
  removeAttachment: [id: string]
  toggleSystemPrompt: []
  send: []
  stop: []
}>()

const { t, locale } = useI18n()
const isEn = computed(() => String(locale.value).startsWith('en'))
const textareaRef = ref<HTMLTextAreaElement | null>(null)
const fileInputRef = ref<HTMLInputElement | null>(null)

const themeOptions = Object.values(PPT_THEMES)
const effectiveMode = computed<ChatMode>(() => props.toolOverride || props.mode)

const placeholderText = computed(() => {
  if (effectiveMode.value === 'image') return t('chatStudio.composer.placeholderImage')
  if (effectiveMode.value === 'ppt') return t('chatStudio.composer.placeholderPpt')
  return t('chatStudio.composer.placeholderChat')
})

function attachmentMeta(att: ChatAttachment): string {
  const parts: string[] = []
  if (att.sizeBytes) parts.push(formatFileSize(att.sizeBytes))
  if (att.pageCount) parts.push(`${att.pageCount}P`)
  if (att.sheetCount) parts.push(`${att.sheetCount}S`)
  return parts.join(' · ') || att.mimeType
}

function autoResize() {
  const el = textareaRef.value
  if (!el) return
  el.style.height = 'auto'
  el.style.height = `${Math.min(el.scrollHeight, 176)}px`
}

watch(
  () => props.modelValue,
  () => {
    void nextTick(autoResize)
  }
)

function handleInput(e: Event) {
  emit('update:modelValue', (e.target as HTMLTextAreaElement).value)
}

function handleKeydown(e: KeyboardEvent) {
  if (e.key === 'Enter' && !e.shiftKey && !e.isComposing) {
    e.preventDefault()
    if (!props.generating && !props.disabled) {
      emit('send')
    }
  }
}

function handlePaste(e: ClipboardEvent) {
  const items = e.clipboardData?.items
  if (!items) return
  const files: File[] = []
  for (let i = 0; i < items.length; i++) {
    const item = items[i]
    if (item.kind === 'file') {
      const f = item.getAsFile()
      if (f) files.push(f)
    }
  }
  if (files.length > 0) {
    e.preventDefault()
    emit('addFiles', files)
  }
}

function handleFileSelect(e: Event) {
  const input = e.target as HTMLInputElement
  const files = input.files ? Array.from(input.files) : []
  if (files.length > 0) {
    emit('addFiles', files)
  }
  input.value = ''
}
</script>
