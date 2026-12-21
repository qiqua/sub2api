<template>
  <div
    ref="scrollContainerRef"
    class="min-h-0 flex-1 overflow-y-auto px-3 py-4 sm:px-6"
    @scroll="handleScroll"
  >
    <!-- 无可用 API Key 引导面板 -->
    <div
      v-if="!hasApiKeys"
      class="mx-auto my-8 max-w-xl rounded-2xl border border-amber-200 bg-amber-50/70 p-6 text-center shadow-xs dark:border-amber-900/50 dark:bg-amber-950/20"
    >
      <div
        class="mx-auto mb-3 flex h-12 w-12 items-center justify-center rounded-2xl bg-amber-500/15 text-amber-600 dark:text-amber-400"
      >
        <Icon name="key" size="lg" />
      </div>
      <h3 class="text-base font-semibold text-gray-900 dark:text-white">
        {{ t('chatStudio.onboarding.noKeyTitle') }}
      </h3>
      <p class="mt-1.5 text-xs leading-relaxed text-gray-600 dark:text-dark-300">
        {{ t('chatStudio.onboarding.noKeyDesc') }}
      </p>
      <div class="mt-4 flex flex-wrap items-center justify-center gap-2.5">
        <button
          type="button"
          :disabled="creatingKey"
          class="inline-flex items-center gap-1.5 rounded-xl bg-primary-600 px-4 py-2 text-xs font-semibold text-white shadow-xs transition hover:bg-primary-500 disabled:opacity-50"
          @click="emit('quickCreateKey')"
        >
          <Icon name="plus" size="sm" />
          {{ creatingKey ? t('common.creating') : t('chatStudio.onboarding.quickCreateKey') }}
        </button>
        <router-link
          to="/keys"
          class="inline-flex items-center gap-1 rounded-xl border border-gray-300 bg-white px-3.5 py-2 text-xs font-medium text-gray-700 transition hover:bg-gray-50 dark:border-dark-600 dark:bg-dark-800 dark:text-dark-200"
        >
          {{ t('chatStudio.onboarding.goToKeys') }}
        </router-link>
      </div>
    </div>

    <!-- 空会话欢迎页与快速上手卡片 -->
    <div
      v-else-if="!session || session.messages.length === 0"
      class="mx-auto flex max-w-3xl flex-col items-center justify-center py-8 text-center sm:py-12"
    >
      <div
        class="mb-3 flex h-12 w-12 items-center justify-center rounded-2xl bg-primary-500/10 text-primary-600 dark:text-primary-400"
      >
        <Icon name="sparkles" size="lg" />
      </div>
      <h2 class="text-xl font-bold text-gray-900 dark:text-white sm:text-2xl">
        {{ t('chatStudio.welcome.title') }}
      </h2>
      <p class="mt-1.5 max-w-xl text-xs leading-relaxed text-gray-500 dark:text-dark-400 sm:text-sm">
        {{ t('chatStudio.welcome.subtitle') }}
      </p>

      <!-- 核心能力胶囊 -->
      <div class="mt-4 flex flex-wrap items-center justify-center gap-1.5 text-[11px]">
        <span
          v-for="pill in capabilityPills"
          :key="pill"
          class="rounded-full border border-gray-200 bg-white px-2.5 py-1 font-medium text-gray-600 dark:border-dark-700 dark:bg-dark-800 dark:text-dark-300"
        >
          {{ pill }}
        </span>
      </div>

      <!-- 示例提示词卡片 -->
      <div class="mt-6 grid w-full grid-cols-1 gap-3 text-left sm:grid-cols-2">
        <button
          v-for="starter in starterCards"
          :key="starter.title"
          type="button"
          class="group flex flex-col justify-between rounded-2xl border border-gray-200 bg-white p-4 transition hover:border-primary-400 hover:shadow-md dark:border-dark-700 dark:bg-dark-800/80 dark:hover:border-primary-500/60"
          @click="emit('selectStarter', starter.mode, starter.prompt)"
        >
          <div>
            <div class="flex items-center justify-between gap-2">
              <span class="text-xs font-semibold text-gray-900 group-hover:text-primary-600 dark:text-white dark:group-hover:text-primary-400">
                {{ starter.title }}
              </span>
              <span class="rounded-md bg-gray-100 px-1.5 py-0.5 text-[10px] font-medium text-gray-500 dark:bg-dark-700 dark:text-dark-300">
                {{ starter.badge }}
              </span>
            </div>
            <p class="mt-1.5 line-clamp-2 text-xs leading-relaxed text-gray-500 dark:text-dark-400">
              {{ starter.prompt }}
            </p>
          </div>
        </button>
      </div>
    </div>

    <!-- 对话消息流 -->
    <div v-else class="mx-auto max-w-4xl space-y-5 pb-4">
      <div
        v-for="msg in session.messages"
        :key="msg.id"
        class="group"
      >
        <!-- 用户消息气泡 -->
        <div v-if="msg.role === 'user'" class="flex flex-col items-end">
          <!-- 用户上传附件预览 -->
          <div v-if="msg.attachments?.length" class="mb-2 flex max-w-[85%] flex-wrap justify-end gap-2">
            <template v-for="att in msg.attachments" :key="att.id">
              <img
                v-if="isImageAttachment(att)"
                :src="att.dataUrl"
                :alt="att.name"
                class="h-20 w-20 rounded-xl border border-gray-200 object-cover shadow-xs dark:border-dark-700"
              />
              <div
                v-else
                class="flex items-center gap-1.5 rounded-xl border border-gray-200 bg-white px-3 py-1.5 text-xs text-gray-700 dark:border-dark-700 dark:bg-dark-800 dark:text-dark-200"
              >
                <Icon name="document" size="xs" class="text-primary-500" />
                <span class="max-w-[180px] truncate font-medium">{{ att.name }}</span>
              </div>
            </template>
          </div>

          <!-- 用户消息编辑态 -->
          <div
            v-if="editingUserMsgId === msg.id"
            class="w-full max-w-2xl rounded-2xl border border-primary-400 bg-white p-3 shadow-sm dark:border-primary-500 dark:bg-dark-800"
          >
            <textarea
              v-model="editingDraft"
              rows="3"
              class="w-full resize-none bg-transparent text-sm text-gray-900 focus:outline-none dark:text-white"
            />
            <div class="mt-2 flex justify-end gap-2">
              <button
                type="button"
                class="rounded-lg px-2.5 py-1 text-xs text-gray-500 hover:bg-gray-100 dark:text-dark-300 dark:hover:bg-dark-700"
                @click="editingUserMsgId = null"
              >
                {{ t('common.cancel') }}
              </button>
              <button
                type="button"
                class="rounded-lg bg-primary-600 px-3 py-1 text-xs font-medium text-white hover:bg-primary-500"
                @click="submitUserEdit(msg.id)"
              >
                {{ t('chatStudio.message.resendEdit') }}
              </button>
            </div>
          </div>

          <!-- 用户消息常规态 -->
          <div v-else class="flex max-w-[85%] items-start gap-1.5">
            <button
              v-if="!generating"
              type="button"
              class="mt-1.5 rounded-lg p-1 text-gray-400 opacity-0 transition hover:bg-gray-100 hover:text-gray-700 group-hover:opacity-100 dark:hover:bg-dark-800 dark:hover:text-white"
              :title="t('common.edit')"
              @click="startUserEdit(msg)"
            >
              <Icon name="edit" size="xs" />
            </button>
            <div
              class="whitespace-pre-wrap break-words rounded-2xl rounded-tr-sm bg-primary-600 px-4 py-2.5 text-sm leading-relaxed text-white shadow-xs"
            >
              {{ msg.content }}
            </div>
          </div>
        </div>

        <!-- AI 助手消息卡片 -->
        <div v-else class="flex items-start gap-3">
          <div
            class="mt-0.5 flex h-8 w-8 shrink-0 items-center justify-center rounded-xl bg-primary-500/10 text-primary-600 dark:bg-primary-500/15 dark:text-primary-400"
          >
            <Icon name="sparkles" size="sm" />
          </div>

          <div class="min-w-0 flex-1">
            <!-- 模型标签 -->
            <div class="mb-1 flex items-center gap-2 text-xs text-gray-500 dark:text-dark-400">
              <span class="font-semibold text-gray-800 dark:text-dark-100">
                {{ msg.model || 'Assistant' }}
              </span>
            </div>

            <!-- 深度思考折叠链 -->
            <details
              v-if="msg.reasoning"
              class="mb-2.5 overflow-hidden rounded-xl border border-gray-200 bg-gray-50/80 text-xs dark:border-dark-700 dark:bg-dark-800/60"
            >
              <summary
                class="flex cursor-pointer select-none items-center gap-1.5 px-3 py-2 font-medium text-gray-600 hover:text-gray-900 dark:text-dark-300 dark:hover:text-white"
              >
                <Icon name="brain" size="xs" class="text-primary-500" />
                <span>
                  {{ t('chatStudio.message.reasoningTitle') }}
                  <template v-if="msg.reasoningMs">
                    ({{ (msg.reasoningMs / 1000).toFixed(1) }}s)
                  </template>
                </span>
              </summary>
              <div
                class="max-h-64 overflow-y-auto border-t border-gray-200/80 px-3.5 py-2.5 whitespace-pre-wrap leading-relaxed text-gray-600 dark:border-dark-700 dark:text-dark-300"
              >
                {{ msg.reasoning }}
              </div>
            </details>

            <!-- 富文本 Markdown 内容（事件委托支持一键复制与 HTML/SVG 沙箱预览） -->
            <div
              v-if="msg.content"
              class="chat-markdown-body prose prose-sm max-w-none break-words text-gray-800 dark:prose-invert dark:text-dark-100"
              v-html="renderMarkdownCached(msg.id, msg.content)"
              @click="handleMarkdownClick"
            />

            <!-- 生成图片网格 -->
            <div v-if="msg.generatedImages?.length" class="mt-3 grid grid-cols-1 gap-3 sm:grid-cols-2">
              <div
                v-for="(img, idx) in msg.generatedImages"
                :key="idx"
                class="group/img relative overflow-hidden rounded-2xl border border-gray-200 bg-gray-50 dark:border-dark-700 dark:bg-dark-800"
              >
                <img
                  :src="img.dataUrl"
                  :alt="img.revisedPrompt || 'Generated Image'"
                  class="max-h-96 w-full cursor-zoom-in object-contain"
                  @click="emit('openImageLightbox', img)"
                />
                <div
                  class="flex items-center justify-between gap-2 border-t border-gray-200/80 bg-white/95 px-3 py-2 text-xs dark:border-dark-700 dark:bg-dark-900/95"
                >
                  <span class="truncate text-[11px] text-gray-500 dark:text-dark-400">
                    {{ img.size }} · {{ img.quality }}
                  </span>
                  <div class="flex items-center gap-1.5">
                    <button
                      type="button"
                      class="inline-flex items-center gap-1 rounded-lg border border-gray-200 px-2 py-0.5 text-[11px] font-medium text-gray-700 hover:bg-gray-100 dark:border-dark-600 dark:text-dark-200 dark:hover:bg-dark-700"
                      @click="emit('useImageAsRef', img)"
                    >
                      <Icon name="refresh" size="xs" />
                      {{ t('chatStudio.message.useAsReference') }}
                    </button>
                    <a
                      :href="img.dataUrl"
                      :download="`image-${Date.now()}.png`"
                      class="inline-flex items-center gap-1 rounded-lg bg-primary-600 px-2 py-0.5 text-[11px] font-medium text-white hover:bg-primary-500"
                    >
                      <Icon name="download" size="xs" />
                      {{ t('common.export') }}
                    </a>
                  </div>
                </div>
              </div>
            </div>

            <!-- 智能 PPT 演示文稿画布 -->
            <PptPreviewCard
              v-if="msg.pptDeck"
              :deck="msg.pptDeck"
              :api-key="apiKeyValue"
              :chat-model="chatModel"
              :image-model="imageModel"
              @change="(nextDeck) => emit('updatePptDeck', msg.id, nextDeck)"
            />

            <!-- 流式生成进度与 PPT 规划状态 -->
            <div
              v-if="generating && isLastMessage(msg.id) && !msg.error"
              class="mt-2 inline-flex items-center gap-2 rounded-xl bg-gray-100 px-3 py-1.5 text-xs text-gray-600 dark:bg-dark-800 dark:text-dark-300"
            >
              <span class="h-2 w-2 animate-ping rounded-full bg-primary-500" />
              <span>{{ pptStatusText || t('chatStudio.message.generating') }}</span>
            </div>

            <!-- 错误提示框 -->
            <div
              v-if="msg.error"
              class="mt-2 flex flex-wrap items-center justify-between gap-2 rounded-xl border border-red-200 bg-red-50 px-3.5 py-2.5 text-xs text-red-700 dark:border-red-900/60 dark:bg-red-950/30 dark:text-red-300"
            >
              <span>{{ msg.error }}</span>
              <button
                v-if="!generating"
                type="button"
                class="inline-flex items-center gap-1 rounded-lg bg-red-600 px-2.5 py-1 font-medium text-white hover:bg-red-500"
                @click="emit('regenerate', msg.id)"
              >
                <Icon name="refresh" size="xs" />
                {{ t('common.tryAgain') }}
              </button>
            </div>

            <!-- 底部遥测指标与操作栏 -->
            <div
              v-if="!generating || !isLastMessage(msg.id)"
              class="mt-2 flex flex-wrap items-center gap-3 text-[11px] text-gray-400 dark:text-dark-400"
            >
              <span v-if="msg.ttftMs !== undefined">TTFT {{ (msg.ttftMs / 1000).toFixed(2) }}s</span>
              <span v-if="tokensPerSec(msg)">{{ tokensPerSec(msg) }} tok/s</span>
              <span v-if="msg.usage?.total_tokens">
                {{ msg.usage.prompt_tokens || 0 }} + {{ msg.usage.completion_tokens || 0 }} =
                {{ msg.usage.total_tokens }} tokens
              </span>

              <div class="flex items-center gap-1">
                <button
                  v-if="msg.content"
                  type="button"
                  class="inline-flex items-center gap-1 rounded px-1.5 py-0.5 hover:bg-gray-100 hover:text-gray-700 dark:hover:bg-dark-800 dark:hover:text-dark-200"
                  @click="copyMessageText(msg.id, msg.content)"
                >
                  <Icon :name="copiedMsgId === msg.id ? 'check' : 'copy'" size="xs" />
                  <span>{{ copiedMsgId === msg.id ? t('common.copied') : t('chatStudio.message.copy') }}</span>
                </button>
                <button
                  v-if="!generating"
                  type="button"
                  class="inline-flex items-center gap-1 rounded px-1.5 py-0.5 hover:bg-gray-100 hover:text-gray-700 dark:hover:bg-dark-800 dark:hover:text-dark-200"
                  @click="emit('regenerate', msg.id)"
                >
                  <Icon name="refresh" size="xs" />
                  <span>{{ t('chatStudio.message.regenerate') }}</span>
                </button>
              </div>
            </div>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
/**
 * [INPUT]: 接收当前会话 session、密钥可用态、流式生成状态与网关配置，依赖 markdown.ts 并按需异步加载 PptPreviewCard
 * [OUTPUT]: 渲染无密钥引导、欢迎页示例卡片与多模态消息流，派发重生成、编辑、灯箱、代码预览与 PPT 更新事件
 * [POS]: views/user/chat 的中央消息视图层，承载富文本、生图网格、思考链与异步 PPT 卡片交互
 * [PROTOCOL]: Update this header on change, then check GEMINI.md
 */
import { computed, defineAsyncComponent, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import { renderMarkdownCached } from './markdown'
import {
  isImageAttachment,
  type ChatMessage,
  type ChatMode,
  type ChatSession,
  type GeneratedImageItem,
  type PptDeck
} from './types'

const PptPreviewCard = defineAsyncComponent(() => import('./PptPreviewCard.vue'))

const props = defineProps<{
  session: ChatSession | null
  hasApiKeys: boolean
  creatingKey: boolean
  generating: boolean
  pptStatusText: string
  apiKeyValue: string
  chatModel: string
  imageModel: string
}>()

const emit = defineEmits<{
  quickCreateKey: []
  selectStarter: [mode: ChatMode, prompt: string]
  regenerate: [assistantMsgId: string]
  editUserMessage: [userMsgId: string, newContent: string]
  openImageLightbox: [img: GeneratedImageItem]
  useImageAsRef: [img: GeneratedImageItem]
  openCodePreview: [code: string, lang: string]
  updatePptDeck: [msgId: string, deck: PptDeck]
}>()

const { t } = useI18n()
const scrollContainerRef = ref<HTMLElement | null>(null)
const userScrolledUp = ref(false)
const copiedMsgId = ref<string | null>(null)
const editingUserMsgId = ref<string | null>(null)
const editingDraft = ref('')

const capabilityPills = computed(() => [
  t('chatStudio.welcome.pillStream'),
  t('chatStudio.welcome.pillVision'),
  t('chatStudio.welcome.pillDocs'),
  t('chatStudio.welcome.pillImage'),
  t('chatStudio.welcome.pillPpt')
])

const starterCards = computed<Array<{ mode: ChatMode; badge: string; title: string; prompt: string }>>(() => [
  {
    mode: 'chat',
    badge: t('chatStudio.modes.chat'),
    title: t('chatStudio.starters.codeTitle'),
    prompt: t('chatStudio.starters.codePrompt')
  },
  {
    mode: 'chat',
    badge: 'HTML',
    title: t('chatStudio.starters.artifactTitle'),
    prompt: t('chatStudio.starters.artifactPrompt')
  },
  {
    mode: 'image',
    badge: t('chatStudio.modes.image'),
    title: t('chatStudio.starters.imageTitle'),
    prompt: t('chatStudio.starters.imagePrompt')
  },
  {
    mode: 'ppt',
    badge: t('chatStudio.modes.ppt'),
    title: t('chatStudio.starters.pptTitle'),
    prompt: t('chatStudio.starters.pptPrompt')
  }
])

function isLastMessage(id: string): boolean {
  const list = props.session?.messages || []
  return list.length > 0 && list[list.length - 1].id === id
}

function tokensPerSec(msg: ChatMessage): string | null {
  const comp = msg.usage?.completion_tokens
  if (!comp || !msg.elapsedMs || msg.elapsedMs <= 0) return null
  const sec = msg.elapsedMs / 1000
  if (sec <= 0.05) return null
  return (comp / sec).toFixed(1)
}

function handleScroll() {
  const el = scrollContainerRef.value
  if (!el) return
  const distanceToBottom = el.scrollHeight - el.scrollTop - el.clientHeight
  userScrolledUp.value = distanceToBottom > 120
}

function scrollToBottom(force = false) {
  if (!force && userScrolledUp.value) return
  void nextTick(() => {
    const el = scrollContainerRef.value
    if (el) {
      el.scrollTop = el.scrollHeight
    }
  })
}

watch(
  () => props.session?.id,
  () => {
    userScrolledUp.value = false
    scrollToBottom(true)
  }
)

watch(
  () => {
    const last = props.session?.messages[props.session.messages.length - 1]
    return `${props.session?.messages.length || 0}:${last?.content?.length || 0}:${last?.reasoning?.length || 0}`
  },
  () => scrollToBottom(false)
)

function startUserEdit(msg: ChatMessage) {
  editingUserMsgId.value = msg.id
  editingDraft.value = msg.content
}

function submitUserEdit(msgId: string) {
  const text = editingDraft.value.trim()
  editingUserMsgId.value = null
  if (text) {
    emit('editUserMessage', msgId, text)
  }
}

let msgCopyTimer: number | null = null
let codeCopyTimer: number | null = null

onBeforeUnmount(() => {
  if (msgCopyTimer !== null) window.clearTimeout(msgCopyTimer)
  if (codeCopyTimer !== null) window.clearTimeout(codeCopyTimer)
})

function safeDecodeURIComponent(encoded: string): string {
  try {
    return decodeURIComponent(encoded)
  } catch {
    return encoded
  }
}

async function copyMessageText(id: string, text: string) {
  try {
    await navigator.clipboard.writeText(text)
    copiedMsgId.value = id
    if (msgCopyTimer !== null) window.clearTimeout(msgCopyTimer)
    msgCopyTimer = window.setTimeout(() => {
      if (copiedMsgId.value === id) copiedMsgId.value = null
      msgCopyTimer = null
    }, 1500)
  } catch {
    copiedMsgId.value = null
  }
}

function handleMarkdownClick(e: MouseEvent) {
  const target = e.target as HTMLElement | null
  if (!target) return

  const copyBtn = target.closest<HTMLButtonElement>('[data-copy-code]')
  if (copyBtn) {
    const encoded = copyBtn.getAttribute('data-copy-code') || ''
    const decoded = safeDecodeURIComponent(encoded)
    if (!copyBtn.dataset.origLabel) {
      copyBtn.dataset.origLabel = copyBtn.textContent || ''
    }
    const orig = copyBtn.dataset.origLabel
    void navigator.clipboard
      ?.writeText(decoded)
      .then(() => {
        copyBtn.textContent = t('common.copied')
        if (codeCopyTimer !== null) window.clearTimeout(codeCopyTimer)
        codeCopyTimer = window.setTimeout(() => {
          copyBtn.textContent = orig
          codeCopyTimer = null
        }, 1400)
      })
      .catch(() => {
        // Ignore clipboard rejection in restricted contexts
      })
    return
  }

  const previewBtn = target.closest<HTMLButtonElement>('[data-preview-code]')
  if (previewBtn) {
    const encoded = previewBtn.getAttribute('data-preview-code') || ''
    const lang = previewBtn.getAttribute('data-preview-lang') || 'html'
    emit('openCodePreview', safeDecodeURIComponent(encoded), lang)
  }
}
</script>

<style scoped>
.chat-markdown-body :deep(p) {
  margin: 0.45rem 0;
  line-height: 1.68;
}
.chat-markdown-body :deep(p:first-child) {
  margin-top: 0;
}
.chat-markdown-body :deep(ul),
.chat-markdown-body :deep(ol) {
  margin: 0.45rem 0;
  padding-left: 1.35rem;
}
.chat-markdown-body :deep(li) {
  margin: 0.2rem 0;
}
.chat-markdown-body :deep(:not(pre) > code) {
  border-radius: 0.35rem;
  background: rgba(148, 163, 184, 0.18);
  padding: 0.12rem 0.38rem;
  font-size: 0.84em;
}
.chat-markdown-body :deep(table) {
  width: 100%;
  border-collapse: collapse;
  margin: 0.65rem 0;
  font-size: 0.84rem;
}
.chat-markdown-body :deep(th),
.chat-markdown-body :deep(td) {
  border: 1px solid rgba(148, 163, 184, 0.3);
  padding: 0.4rem 0.65rem;
  text-align: left;
}
.chat-markdown-body :deep(blockquote) {
  border-left: 3px solid #3b82f6;
  padding-left: 0.75rem;
  color: #64748b;
  margin: 0.5rem 0;
}
.chat-markdown-body :deep(.hljs-comment) {
  color: #8b949e;
  font-style: italic;
}
.chat-markdown-body :deep(.hljs-string) {
  color: #a5d6ff;
}
.chat-markdown-body :deep(.hljs-keyword) {
  color: #ff7b72;
  font-weight: 600;
}
.chat-markdown-body :deep(.hljs-number) {
  color: #79c0ff;
}
</style>
