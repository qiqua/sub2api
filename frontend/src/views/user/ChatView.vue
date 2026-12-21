<template>
  <AppLayout>
    <div
      class="app-page-fixed relative flex rounded-2xl border border-gray-200 bg-white shadow-xs dark:border-dark-700 dark:bg-dark-900"
      @dragenter.prevent="onDragEnter"
      @dragover.prevent="onDragOver"
      @dragleave.prevent="onDragLeave"
      @drop.prevent="onDrop"
    >
      <!-- 全屏拖拽上传遮罩 -->
      <div
        v-if="draggingFiles"
        class="pointer-events-none absolute inset-0 z-40 flex flex-col items-center justify-center bg-primary-600/15 backdrop-blur-xs"
      >
        <div class="rounded-2xl border-2 border-dashed border-primary-500 bg-white/95 px-8 py-6 text-center shadow-xl dark:bg-dark-900/95">
          <Icon name="upload" size="xl" class="mx-auto mb-2 text-primary-600 dark:text-primary-400" />
          <div class="text-sm font-semibold text-gray-900 dark:text-white">
            {{ t('chatStudio.composer.dropFilesTitle') }}
          </div>
          <div class="mt-1 text-xs text-gray-500 dark:text-dark-400">
            {{ t('chatStudio.composer.attachHint') }}
          </div>
        </div>
      </div>

      <!-- 左侧多会话历史栏 -->
      <ChatSidebar
        :sessions="sessions"
        :active-id="activeSession?.id || ''"
        :mobile-open="mobileSidebarOpen"
        @select="selectSession"
        @create="createNewSession"
        @delete="handleDeleteSession"
        @rename="handleRenameSession"
        @toggle-pin="handleTogglePin"
        @close-mobile="mobileSidebarOpen = false"
      />

      <!-- 右侧主工作区 -->
      <div class="flex min-h-0 min-w-0 flex-1 flex-col">
        <!-- 顶部工具栏：移动端历史按钮、三合一模式切换、API Key 与权限作用域模型选择、导出会话 -->
        <div
          class="flex flex-wrap items-center justify-between gap-2 border-b border-gray-200 bg-gray-50/60 px-3 py-2.5 dark:border-dark-700 dark:bg-dark-800/60 sm:px-5"
        >
          <div class="flex items-center gap-2">
            <button
              type="button"
              class="inline-flex items-center justify-center rounded-lg border border-gray-200 bg-white p-1.5 text-gray-600 hover:bg-gray-100 dark:border-dark-600 dark:bg-dark-800 dark:text-dark-200 md:hidden"
              @click="mobileSidebarOpen = true"
            >
              <Icon name="menu" size="sm" />
            </button>

            <!-- 对话 / 生图 / PPT 三模式选项卡 -->
            <div class="inline-flex rounded-xl border border-gray-200 bg-white p-0.5 text-xs dark:border-dark-700 dark:bg-dark-900">
              <button
                v-for="m in modeTabs"
                :key="m.id"
                type="button"
                class="inline-flex items-center gap-1 rounded-lg px-2.5 py-1.5 font-semibold transition"
                :class="
                  currentMode === m.id
                    ? 'bg-primary-600 text-white shadow-2xs'
                    : 'text-gray-600 hover:text-gray-900 dark:text-dark-300 dark:hover:text-white'
                "
                @click="switchMode(m.id)"
              >
                <Icon :name="m.icon" size="xs" />
                <span>{{ m.label }}</span>
              </button>
            </div>
          </div>

          <!-- 右侧密钥、模型与导出选择 -->
          <div class="flex flex-wrap items-center gap-2">
            <!-- API Key 选择器 -->
            <div class="flex items-center gap-1">
              <Icon name="key" size="xs" class="hidden text-gray-400 sm:inline" />
              <select
                v-model="selectedKeyId"
                :disabled="activeKeys.length === 0 || generating"
                class="max-w-[165px] truncate rounded-lg border border-gray-200 bg-white px-2.5 py-1.5 text-xs font-medium text-gray-800 focus:border-primary-500 focus:outline-none disabled:opacity-50 dark:border-dark-700 dark:bg-dark-800 dark:text-dark-100"
              >
                <option v-if="activeKeys.length === 0" :value="null">
                  {{ t('chatStudio.toolbar.noActiveKey') }}
                </option>
                <option v-for="k in activeKeys" :key="k.id" :value="k.id">
                  {{ k.name }}{{ k.group?.name ? ` (${k.group.name})` : '' }}
                </option>
              </select>
            </div>

            <!-- 模型选择器（自动按当前 Key 权限过滤） -->
            <div class="flex items-center gap-1">
              <select
                v-model="selectedModel"
                :disabled="availableModelsForMode.length === 0 || loadingModels || generating"
                class="max-w-[210px] truncate rounded-lg border border-gray-200 bg-white px-2.5 py-1.5 text-xs font-medium text-gray-800 focus:border-primary-500 focus:outline-none disabled:opacity-50 dark:border-dark-700 dark:bg-dark-800 dark:text-dark-100"
              >
                <option v-if="loadingModels" value="">
                  {{ t('chatStudio.toolbar.loadingModels') }}
                </option>
                <option v-else-if="availableModelsForMode.length === 0" value="">
                  {{ t('chatStudio.toolbar.noModels') }}
                </option>
                <option v-for="mid in availableModelsForMode" :key="mid" :value="mid">
                  {{ mid }}
                </option>
              </select>

              <button
                type="button"
                :disabled="!selectedApiKey || loadingModels"
                class="rounded-lg border border-gray-200 bg-white p-1.5 text-gray-500 transition hover:bg-gray-100 hover:text-gray-800 disabled:opacity-40 dark:border-dark-700 dark:bg-dark-800 dark:text-dark-300 dark:hover:text-white"
                :title="t('common.refresh')"
                @click="refreshModels"
              >
                <Icon name="refresh" size="xs" :class="loadingModels ? 'animate-spin' : ''" />
              </button>
            </div>

            <!-- 导出当前会话为 Markdown -->
            <button
              v-if="activeSession && activeSession.messages.length > 0"
              type="button"
              class="inline-flex items-center gap-1 rounded-lg border border-gray-200 bg-white px-2.5 py-1.5 text-xs font-medium text-gray-700 transition hover:bg-gray-100 dark:border-dark-700 dark:bg-dark-800 dark:text-dark-200 dark:hover:bg-dark-700"
              :title="t('chatStudio.toolbar.exportMarkdown')"
              @click="handleExportSession"
            >
              <Icon name="download" size="xs" />
              <span class="hidden lg:inline">.md</span>
            </button>
          </div>
        </div>

        <div
          v-if="modelsError"
          class="border-b border-amber-200 bg-amber-50/80 px-4 py-1.5 text-xs text-amber-700 dark:border-amber-900/50 dark:bg-amber-950/30 dark:text-amber-300"
        >
          {{ modelsError }}
        </div>

        <!-- 可折叠系统提示词与角色预设栏 -->
        <ChatSystemPromptBar
          v-if="showSystemPrompt && activeSession"
          :model-value="activeSession.systemPrompt || ''"
          :custom-presets="customPresets"
          @update:model-value="handleUpdateSystemPrompt"
          @save-custom-preset="saveAsCustomPreset"
          @remove-custom-preset="removeCustomPreset"
          @collapse="showSystemPrompt = false"
        />

        <!-- 中央消息滚动区 -->
        <ChatMessageList
          :session="activeSession"
          :has-api-keys="activeKeys.length > 0"
          :creating-key="creatingKey"
          :generating="generating"
          :ppt-status-text="pptStatusText"
          :api-key-value="selectedApiKey?.key || ''"
          :chat-model="bestChatModel"
          :image-model="bestImageModel"
          @quick-create-key="handleQuickCreateKey"
          @select-starter="handleSelectStarter"
          @regenerate="handleRegenerate"
          @edit-user-message="handleEditUserMessage"
          @open-image-lightbox="lightboxImage = $event"
          @use-image-as-ref="handleUseImageAsRef"
          @open-code-preview="openCodePreview"
          @update-ppt-deck="handleUpdatePptDeck"
        />

        <!-- 底部多模态输入台 -->
        <ChatComposer
          v-model="inputDraft"
          v-model:tool-override="toolOverride"
          v-model:reasoning-effort="reasoningEffort"
          v-model:image-size="imageSize"
          v-model:image-quality="imageQuality"
          v-model:ppt-theme="pptTheme"
          v-model:ppt-auto-illustrate="pptAutoIllustrate"
          :mode="currentMode"
          :attachments="pendingAttachments"
          :parsing-files="parsingFiles"
          :parse-error="parseError"
          :generating="generating"
          :disabled="!selectedApiKey || !selectedModel"
          :has-image-models="allowedModels.imageModels.length > 0"
          :system-prompt-active="Boolean(activeSession?.systemPrompt?.trim()) || showSystemPrompt"
          @add-files="handleAddFiles"
          @remove-attachment="removePendingAttachment"
          @toggle-system-prompt="showSystemPrompt = !showSystemPrompt"
          @send="handleSend"
          @stop="handleStop"
        />
      </div>

      <!-- 生图大图灯箱 -->
      <Teleport to="body">
        <div
          v-if="lightboxImage"
          role="dialog"
          aria-modal="true"
          class="fixed inset-0 z-50 flex items-center justify-center bg-black/85 p-4 backdrop-blur-xs"
          @click="lightboxImage = null"
        >
          <img
            :src="lightboxImage.dataUrl"
            alt=""
            class="max-h-[90vh] max-w-[92vw] rounded-2xl object-contain shadow-2xl"
            @click.stop
          />
        </div>
      </Teleport>

      <!-- 代码实时预览隔离沙箱弹窗 -->
      <ArtifactPreviewModal
        v-if="previewArtifact"
        :code="previewArtifact.code"
        :lang="previewArtifact.lang"
        @close="previewArtifact = null"
      />
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
/**
 * [INPUT]: 依赖 AppLayout、keysAPI、authStore 与 ./chat/* 子模块（按需异步加载沙箱预览弹窗与文件解析器）
 * [OUTPUT]: 提供用户端三合一在线对话、AI 生图与智能 PPT 工作台页面视图（/chat）
 * [POS]: views/user 的核心在线体验入口，复用用户真实 API Key 直连 /v1 网关并本地持久化会话
 * [PROTOCOL]: Update this header on change, then check GEMINI.md
 */
import { computed, defineAsyncComponent, onMounted, onUnmounted, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import AppLayout from '@/components/layout/AppLayout.vue'
import Icon from '@/components/icons/Icon.vue'
import { keysAPI } from '@/api/keys'
import { useAuthStore } from '@/stores/auth'
import type { ApiKey } from '@/types'
import ChatSidebar from './chat/ChatSidebar.vue'
import ChatMessageList from './chat/ChatMessageList.vue'
import ChatComposer from './chat/ChatComposer.vue'

const ChatSystemPromptBar = defineAsyncComponent(() =>
  import('./chat/ChatSystemPromptBar.vue').then((m) => m.default)
)
const ArtifactPreviewModal = defineAsyncComponent(() =>
  import('./chat/ArtifactPreviewModal.vue').then((m) => m.default)
)
import {
  buildNewChatSession,
  exportChatSessionAsMarkdown,
  makeChatId as makeId,
  useChatDragAndLightbox
} from './chat/useChatDragAndLightbox'
import {
  deleteSession as deleteStoredSession,
  loadCustomPresets,
  loadSessions,
  saveCustomPresets,
  saveSession,
  sortSessions
} from './chat/storage'
import {
  buildConversationTranscript,
  fetchAllowedModels,
  generateOrEditImage,
  generatePptDeck,
  streamChatCompletion
} from './chat/api'
import type {
  AllowedModelsResult,
  ChatAttachment,
  ChatMessage,
  ChatMode,
  ChatSession,
  EffortLevel,
  GeneratedImageItem,
  ImageQuality,
  ImageSize,
  PptDeck,
  PptThemeId,
  PromptPreset,
  ToolOverrideMode
} from './chat/types'

const { t } = useI18n()
const authStore = useAuthStore()

const userId = computed(() => authStore.user?.id || 'guest')

const activeKeys = ref<ApiKey[]>([])
const selectedKeyId = ref<number | null>(null)
const creatingKey = ref(false)

const allowedModels = ref<AllowedModelsResult>({ all: [], chatModels: [], imageModels: [] })
const loadingModels = ref(false)
const modelsError = ref('')

const sessions = ref<ChatSession[]>([])
const activeSessionId = ref('')
const mobileSidebarOpen = ref(false)

const inputDraft = ref('')
const toolOverride = ref<ToolOverrideMode>(null)
const pendingAttachments = ref<ChatAttachment[]>([])
const parsingFiles = ref(false)
const parseError = ref('')

const reasoningEffort = ref<EffortLevel>('')
const imageSize = ref<ImageSize>('1024x1024')
const imageQuality = ref<ImageQuality>('medium')
const pptTheme = ref<PptThemeId>('ocean')
const pptAutoIllustrate = ref(true)

const showSystemPrompt = ref(false)
const customPresets = ref<PromptPreset[]>([])

const generating = ref(false)
const generatingSessionId = ref<string | null>(null)
const pptStatusText = ref('')
const previewArtifact = ref<{ code: string; lang: string } | null>(null)

let activeAbortController: AbortController | null = null
let refreshModelsSeq = 0

const { draggingFiles, lightboxImage, onDragEnter, onDragOver, onDragLeave, onDrop } =
  useChatDragAndLightbox((files) => {
    void handleAddFiles(files)
  })

const modeTabs = computed<Array<{ id: ChatMode; label: string; icon: 'chat' | 'image' | 'sparkles' }>>(() => [
  { id: 'chat', label: t('chatStudio.modes.chat'), icon: 'chat' },
  { id: 'image', label: t('chatStudio.modes.image'), icon: 'image' },
  { id: 'ppt', label: t('chatStudio.modes.ppt'), icon: 'sparkles' }
])

const activeSession = computed<ChatSession | null>(() => sessions.value.find((s) => s.id === activeSessionId.value) || null)
const currentMode = computed<ChatMode>(() => activeSession.value?.mode || 'chat')
const effectiveMode = computed<ChatMode>(() => toolOverride.value || currentMode.value)
const selectedApiKey = computed<ApiKey | null>(() => activeKeys.value.find((k) => k.id === selectedKeyId.value) || activeKeys.value[0] || null)

const availableModelsForMode = computed<string[]>(() =>
  effectiveMode.value === 'image'
    ? allowedModels.value.imageModels
    : allowedModels.value.chatModels.length > 0
      ? allowedModels.value.chatModels
      : allowedModels.value.all
)

const bestChatModel = computed(
  () => (effectiveMode.value !== 'image' ? selectedModel.value : '') || allowedModels.value.chatModels[0] || allowedModels.value.all[0] || ''
)
const bestImageModel = computed(() => allowedModels.value.imageModels[0] || '')

const selectedModel = computed({
  get: () => {
    const current = activeSession.value?.model || ''
    if (current && availableModelsForMode.value.includes(current)) {
      return current
    }
    return availableModelsForMode.value[0] || ''
  },
  set: (val: string) => {
    if (activeSession.value) {
      activeSession.value.model = val
      void persistActiveSession()
    }
  }
})

async function persistSession(target: ChatSession | null) {
  if (!target || !sessions.value.some((s) => s.id === target.id)) return
  target.updatedAt = Date.now()
  sessions.value = sortSessions(sessions.value)
  await saveSession(userId.value, target)
}

async function persistActiveSession() {
  await persistSession(activeSession.value)
}

function createNewSession(mode: ChatMode = 'chat') {
  if (generating.value) return
  const created = buildNewChatSession(t('chatStudio.sidebar.untitled'), mode, selectedKeyId.value)
  sessions.value = sortSessions([created, ...sessions.value])
  activeSessionId.value = created.id
  toolOverride.value = null
  void saveSession(userId.value, created)
}

function selectSession(id: string) {
  if (generating.value) return
  activeSessionId.value = id
  const sess = sessions.value.find((s) => s.id === id)
  if (sess?.keyId && activeKeys.value.some((k) => k.id === sess.keyId)) {
    selectedKeyId.value = sess.keyId
  }
  toolOverride.value = null
}

async function handleDeleteSession(id: string) {
  if (generating.value && generatingSessionId.value === id) {
    handleStop()
  }
  await deleteStoredSession(userId.value, id)
  sessions.value = sessions.value.filter((s) => s.id !== id)
  if (activeSessionId.value === id) {
    if (sessions.value.length > 0) {
      activeSessionId.value = sessions.value[0].id
    } else if (!generating.value) {
      createNewSession('chat')
    }
  }
}

async function handleRenameSession(id: string, title: string) {
  const target = sessions.value.find((s) => s.id === id)
  if (!target) return
  target.title = title
  await saveSession(userId.value, target)
}

async function handleTogglePin(id: string) {
  const target = sessions.value.find((s) => s.id === id)
  if (!target) return
  target.pinned = !target.pinned
  sessions.value = sortSessions(sessions.value)
  await saveSession(userId.value, target)
}

function switchMode(mode: ChatMode) {
  if (generating.value) return
  if (!activeSession.value) return createNewSession(mode)
  toolOverride.value = null
  if (activeSession.value.messages.length === 0) {
    activeSession.value.mode = mode
    void persistActiveSession()
  } else if (activeSession.value.mode !== mode) {
    createNewSession(mode)
  }
}

async function loadUserKeys() {
  try {
    const res = await keysAPI.list(1, 100, { status: 'active' })
    activeKeys.value = (res.items || []).filter((k) => k.status === 'active' && k.key)
    if (activeKeys.value.length > 0 && !selectedKeyId.value) selectedKeyId.value = activeKeys.value[0].id
  } catch {
    activeKeys.value = []
  }
}

async function handleQuickCreateKey() {
  creatingKey.value = true
  modelsError.value = ''
  try {
    const created = await keysAPI.create('AI Chat Key')
    await loadUserKeys()
    selectedKeyId.value = created.id
  } catch (err: unknown) {
    modelsError.value = err instanceof Error ? err.message : String(err)
  } finally {
    creatingKey.value = false
  }
}

async function refreshModels() {
  const seq = ++refreshModelsSeq
  const keyObj = selectedApiKey.value
  if (!keyObj?.key) {
    allowedModels.value = { all: [], chatModels: [], imageModels: [] }
    loadingModels.value = false
    return
  }
  loadingModels.value = true
  modelsError.value = ''
  try {
    const res = await fetchAllowedModels(keyObj.key)
    if (seq !== refreshModelsSeq) return
    allowedModels.value = res
    if (activeSession.value && !activeSession.value.model && availableModelsForMode.value[0]) {
      activeSession.value.model = availableModelsForMode.value[0]
    }
  } catch (err: unknown) {
    if (seq !== refreshModelsSeq) return
    modelsError.value = err instanceof Error ? err.message : String(err)
    allowedModels.value = { all: [], chatModels: [], imageModels: [] }
  } finally {
    if (seq === refreshModelsSeq) {
      loadingModels.value = false
    }
  }
}

watch(selectedKeyId, (nextId) => {
  if (activeSession.value && nextId) {
    activeSession.value.keyId = nextId
    void persistActiveSession()
  }
  void refreshModels()
})

async function handleAddFiles(files: File[]) {
  parsingFiles.value = true
  parseError.value = ''
  try {
    const { parseAttachmentFile } = await import('./chat/fileParser')
    for (const file of files.slice(0, 8)) {
      const parsed = await parseAttachmentFile(file, makeId)
      pendingAttachments.value.push(parsed)
    }
  } catch (err: unknown) {
    parseError.value = err instanceof Error ? err.message : String(err)
  } finally {
    parsingFiles.value = false
  }
}

function removePendingAttachment(id: string) {
  pendingAttachments.value = pendingAttachments.value.filter((a) => a.id !== id)
}

function handleUpdateSystemPrompt(prompt: string) {
  if (!activeSession.value) return
  activeSession.value.systemPrompt = prompt
  void persistActiveSession()
}

function saveAsCustomPreset(title: string) {
  const prompt = activeSession.value?.systemPrompt?.trim() || ''
  if (!title.trim() || !prompt) return
  customPresets.value.push({ id: makeId('preset'), title: title.trim(), prompt })
  saveCustomPresets(userId.value, customPresets.value)
}

function removeCustomPreset(id: string) {
  customPresets.value = customPresets.value.filter((p) => p.id !== id)
  saveCustomPresets(userId.value, customPresets.value)
}

function handleSelectStarter(mode: ChatMode, prompt: string) {
  switchMode(mode)
  inputDraft.value = prompt
}

function handleUseImageAsRef(img: GeneratedImageItem) {
  pendingAttachments.value.push({
    id: makeId('imgref'),
    name: 'reference.png',
    mimeType: 'image/png',
    dataUrl: img.dataUrl,
    kind: 'image'
  })
  if (currentMode.value === 'chat') {
    toolOverride.value = 'image'
  }
}

function openCodePreview(code: string, lang: string) {
  previewArtifact.value = { code, lang }
}

function handleUpdatePptDeck(msgId: string, nextDeck: PptDeck) {
  const msg = activeSession.value?.messages.find((m) => m.id === msgId)
  if (!msg) return
  msg.pptDeck = nextDeck
  void persistActiveSession()
}

async function handleExportSession() {
  if (activeSession.value) await exportChatSessionAsMarkdown(activeSession.value)
}

function handleStop() {
  activeAbortController?.abort()
  activeAbortController = null
  generating.value = false
  generatingSessionId.value = null
  pptStatusText.value = ''
}

async function runGenerationForTurn(
  targetSession: ChatSession,
  runMode: ChatMode,
  assistantMsg: ChatMessage,
  priorMessages: ChatMessage[]
) {
  const keyStr = selectedApiKey.value?.key || ''
  const modelId = selectedModel.value
  if (!keyStr || !modelId) return

  generating.value = true
  generatingSessionId.value = targetSession.id
  pptStatusText.value = ''
  const controller = new AbortController()
  activeAbortController = controller

  try {
    if (runMode === 'image') {
      const lastUser = priorMessages[priorMessages.length - 1]
      const imgs = await generateOrEditImage({
        apiKey: keyStr,
        model: modelId,
        prompt: lastUser?.content || 'High quality illustration',
        size: imageSize.value,
        quality: imageQuality.value,
        referenceImages: lastUser?.attachments,
        signal: controller.signal
      })
      assistantMsg.generatedImages = imgs
      assistantMsg.elapsedMs = imgs[0]?.elapsedMs
    } else if (runMode === 'ppt') {
      const lastUser = priorMessages[priorMessages.length - 1]
      const prevDeck = [...priorMessages]
        .reverse()
        .find((m) => m.role === 'assistant' && m.pptDeck)?.pptDeck
      const contextMsgs = priorMessages.slice(0, -1)
      const deck = await generatePptDeck({
        apiKey: keyStr,
        model: modelId,
        topic: lastUser?.content || t('chatStudio.ppt.defaultTopic'),
        theme: pptTheme.value,
        previousDeck: prevDeck || null,
        conversationContext: contextMsgs.length > 0 ? buildConversationTranscript(contextMsgs) : undefined,
        attachments: lastUser?.attachments,
        autoIllustrate: pptAutoIllustrate.value,
        imageModel: bestImageModel.value || undefined,
        signal: controller.signal,
        onStatus: (status) => {
          pptStatusText.value = status
        }
      })
      assistantMsg.pptDeck = deck
      assistantMsg.content = t('chatStudio.ppt.generatedSummary', {
        title: deck.title,
        count: deck.slides.length
      })
    } else {
      const reasoningStart = Date.now()
      const result = await streamChatCompletion({
        apiKey: keyStr,
        model: modelId,
        messages: priorMessages,
        systemPrompt: targetSession.systemPrompt,
        reasoningEffort: reasoningEffort.value,
        signal: controller.signal,
        onDelta: ({ content, reasoning, usage }) => {
          if (reasoning) {
            assistantMsg.reasoning = (assistantMsg.reasoning || '') + reasoning
            assistantMsg.reasoningMs = Date.now() - reasoningStart
          }
          if (content) {
            assistantMsg.content += content
          }
          if (usage) {
            assistantMsg.usage = usage
          }
        }
      })
      assistantMsg.content = result.content
      if (result.reasoning) assistantMsg.reasoning = result.reasoning
      assistantMsg.usage = result.usage
      assistantMsg.ttftMs = result.ttftMs
      assistantMsg.elapsedMs = result.elapsedMs
    }
  } catch (err: unknown) {
    if (!controller.signal.aborted) {
      assistantMsg.error = err instanceof Error ? err.message : String(err)
    }
  } finally {
    generating.value = false
    generatingSessionId.value = null
    pptStatusText.value = ''
    activeAbortController = null
    await persistSession(targetSession)
  }
}

async function handleSend() {
  if (generating.value || !selectedApiKey.value || !selectedModel.value) return
  const text = inputDraft.value.trim()
  if (!text && pendingAttachments.value.length === 0) return

  if (!activeSession.value) {
    createNewSession('chat')
  }
  const sess = activeSession.value!
  const runMode = effectiveMode.value
  const attachmentFallbackPrompt =
    runMode === 'image'
      ? t('chatStudio.message.editImageAttachment')
      : runMode === 'ppt'
        ? t('chatStudio.message.pptFromAttachment')
        : t('chatStudio.message.analyzeAttachment')

  const userMsg: ChatMessage = {
    id: makeId('usr'),
    role: 'user',
    content: text || (pendingAttachments.value.length > 0 ? attachmentFallbackPrompt : ''),
    attachments: pendingAttachments.value.length > 0 ? [...pendingAttachments.value] : undefined,
    createdAt: Date.now()
  }

  if (sess.messages.length === 0 && userMsg.content) {
    sess.title = userMsg.content.replace(/\s+/g, ' ').slice(0, 28)
  }

  const assistantMsg: ChatMessage = {
    id: makeId('ast'),
    role: 'assistant',
    content: '',
    model: selectedModel.value,
    createdAt: Date.now()
  }

  sess.messages.push(userMsg, assistantMsg)
  const reactiveAssistant = sess.messages[sess.messages.length - 1]
  const priorMessages = sess.messages.slice(0, -1)

  inputDraft.value = ''
  pendingAttachments.value = []
  toolOverride.value = null

  await runGenerationForTurn(sess, runMode, reactiveAssistant, priorMessages)
}

async function handleRegenerate(assistantMsgId: string) {
  if (generating.value || !activeSession.value) return
  const sess = activeSession.value
  const idx = sess.messages.findIndex((m) => m.id === assistantMsgId)
  if (idx < 1) return
  const target = sess.messages[idx]
  target.content = ''
  target.reasoning = undefined
  target.reasoningMs = undefined
  target.generatedImages = undefined
  target.pptDeck = undefined
  target.error = undefined
  target.model = selectedModel.value

  const runMode: ChatMode = currentMode.value
  const prior = sess.messages.slice(0, idx)
  await runGenerationForTurn(sess, runMode, target, prior)
}

async function handleEditUserMessage(userMsgId: string, newContent: string) {
  if (generating.value || !activeSession.value) return
  const sess = activeSession.value
  const idx = sess.messages.findIndex((m) => m.id === userMsgId)
  if (idx < 0) return
  sess.messages[idx].content = newContent
  sess.messages.splice(idx + 1)

  const assistantMsg: ChatMessage = {
    id: makeId('ast'),
    role: 'assistant',
    content: '',
    model: selectedModel.value,
    createdAt: Date.now()
  }
  sess.messages.push(assistantMsg)
  const reactiveAssistant = sess.messages[sess.messages.length - 1]
  const prior = sess.messages.slice(0, -1)
  await runGenerationForTurn(sess, currentMode.value, reactiveAssistant, prior)
}

onMounted(async () => {
  customPresets.value = loadCustomPresets(userId.value)
  const stored = await loadSessions(userId.value)
  if (stored.length > 0) {
    sessions.value = stored
    activeSessionId.value = stored[0].id
  } else {
    createNewSession('chat')
  }
  const prevKeyId = selectedKeyId.value
  await loadUserKeys()
  if (activeSession.value?.keyId && activeKeys.value.some((k) => k.id === activeSession.value?.keyId)) {
    selectedKeyId.value = activeSession.value.keyId
  }
  if (selectedKeyId.value === prevKeyId) {
    await refreshModels()
  }
})

onUnmounted(() => {
  activeAbortController?.abort()
})
</script>
