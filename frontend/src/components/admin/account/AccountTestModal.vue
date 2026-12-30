<template>
  <BaseDialog
    :show="show"
    :title="t('admin.accounts.testAccountConnection')"
    width="normal"
    @close="handleClose"
  >
    <div class="space-y-4">
      <!-- Account Info Card -->
      <div
        v-if="account"
        class="flex items-center justify-between rounded-xl border border-gray-200 bg-gradient-to-r from-gray-50 to-gray-100 p-3 dark:border-dark-500 dark:from-dark-700 dark:to-dark-600"
      >
        <div class="flex items-center gap-3">
          <div
            class="flex h-10 w-10 items-center justify-center rounded-lg bg-gradient-to-br from-primary-500 to-primary-600"
          >
            <Icon name="play" size="md" class="text-white" :stroke-width="2" />
          </div>
          <div>
            <div class="font-semibold text-gray-900 dark:text-gray-100">{{ account.name }}</div>
            <div class="flex items-center gap-1.5 text-xs text-gray-500 dark:text-gray-400">
              <span
                class="rounded bg-gray-200 px-1.5 py-0.5 text-[10px] font-medium uppercase dark:bg-dark-500"
              >
                {{ account.type }}
              </span>
              <span>{{ t('admin.accounts.account') }}</span>
            </div>
          </div>
        </div>
        <span
          :class="[
            'rounded-full px-2.5 py-1 text-xs font-semibold',
            account.status === 'active'
              ? 'bg-green-100 text-green-700 dark:bg-green-500/20 dark:text-green-400'
              : 'bg-gray-100 text-gray-600 dark:bg-gray-700 dark:text-gray-400'
          ]"
        >
          {{ account.status }}
        </span>
      </div>

      <div v-if="account" class="space-y-1.5">
        <label :for="`${fieldId}-mode`" class="input-label">{{ t('admin.accounts.manual.mode') }}</label>
        <Select
          :id="`${fieldId}-mode`"
          v-model="testMode"
          :aria-label="t('admin.accounts.manual.mode')"
          :options="modeOptions"
          :disabled="loadingModels || status === 'connecting'"
        />
        <p v-if="catalogFailed" role="alert" class="input-hint">{{ t('admin.accounts.manual.catalogError') }}</p>
        <p v-else-if="manualMode && !loadingModels && availableModels.length === 0" role="status" class="input-hint">{{ t('admin.accounts.manual.catalogEmpty') }}</p>
        <p v-if="onlyMediaModels" role="status" class="input-hint">{{ t('admin.accounts.manual.onlyMedia') }}</p>
        <p v-else-if="isGrokAccount && !manualMode" class="input-hint">{{ t('admin.accounts.grok.testModeHint') }}</p>
      </div>

      <div v-if="showModelSelect" class="space-y-1.5">
        <label :for="`${fieldId}-model`" class="text-sm font-medium text-gray-700 dark:text-gray-300">
          {{ t('admin.accounts.selectTestModel') }}
        </label>
        <Select
          :id="`${fieldId}-model`"
          :aria-label="t('admin.accounts.selectTestModel')"
          v-model="selectedModelId"
          :options="modelOptionsForMode"
          :disabled="loadingModels || status === 'connecting'"
          value-key="id"
          label-key="display_name"
          searchable
          :creatable="!manualMode"
          :creatable-prefix="t('admin.accounts.useCustomTestModel')"
          :placeholder="loadingModels ? t('common.loading') + '...' : t('admin.accounts.selectTestModel')"
        />
        <p
          v-if="!manualMode && !loadingModels && !catalogFailed && modelOptionsForMode.length === 0"
          role="status"
          class="text-xs text-amber-600 dark:text-amber-400"
        >
          {{ t('admin.accounts.emptyTestModelsHint') }}
        </p>
      </div>


      <div v-if="supportsPromptInput" class="space-y-1.5">
        <TextArea
          :id="`${fieldId}-prompt`"
          :error="manualMode && promptTooLong ? t('admin.accounts.manual.promptLimit') : ''"
          :required="manualMode"
          v-model="testPrompt"
          :label="promptInputLabel"
          :placeholder="promptInputPlaceholder"
          :hint="promptInputHint"
          :disabled="status === 'connecting'"
          rows="3"
        />
      </div>
      <p
        v-else-if="isGrokAccount && promptInputHint"
        class="text-xs text-gray-500 dark:text-gray-400"
      >
        {{ promptInputHint }}
      </p>
      <TextArea
        v-if="testMode === 'tihu'"
        :id="`${fieldId}-answer`"
        v-model="expectedAnswer"
        :label="t('admin.accounts.manual.answer')"
        :hint="t('admin.accounts.manual.answerHint')"
        :error="answerTooLong ? t('admin.accounts.manual.answerLimit') : ''"
        :disabled="status === 'connecting'"
        required
        rows="2"
      />
      <TextArea
        v-if="typeSafeTihu"
        :id="`${fieldId}-choices`"
        v-model="choices"
        :label="t('admin.accounts.manual.choices')"
        :hint="t('admin.accounts.manual.choicesHint')"
        :error="validChoices ? '' : t('admin.accounts.manual.choicesHint')"
        :disabled="status === 'connecting'"
        required
        rows="5"
      />
      <p v-if="typeSafePelican" role="status" class="input-hint">{{ t('admin.accounts.manual.classifier') }}</p>

      <!-- Optional media uploads for real generation / transcription -->
      <div v-if="supportsImageUpload" class="space-y-1.5">
        <label class="text-sm font-medium text-gray-700 dark:text-gray-300">
          {{ imageUploadLabel }}
        </label>
        <div class="flex items-center gap-3">
          <button
            type="button"
            class="btn btn-secondary btn-sm shrink-0"
            :disabled="status === 'connecting'"
            @click="imageFileInput?.click()"
          >
            {{ t('admin.accounts.grok.chooseImageFile') }}
          </button>
          <span class="min-w-0 truncate text-xs text-gray-500 dark:text-gray-400">
            {{
              uploadImageName
                ? t('common.selectedFile', { name: uploadImageName })
                : t('common.noFileSelected')
            }}
          </span>
          <input
            ref="imageFileInput"
            type="file"
            accept="image/png,image/jpeg,image/webp,image/gif"
            class="hidden"
            :disabled="status === 'connecting'"
            @change="onImageFileChange"
          />
        </div>
        <p class="text-xs text-gray-500 dark:text-gray-400">{{ imageUploadHint }}</p>
        <div v-if="uploadImagePreview" class="overflow-hidden rounded-lg border border-gray-200 dark:border-dark-500">
          <img
            :src="uploadImagePreview"
            :alt="t('admin.accounts.grok.uploadPreviewAlt')"
            class="max-h-40 w-full object-contain bg-gray-50 dark:bg-dark-700"
          />
        </div>
      </div>

      <div v-if="supportsAudioUpload" class="space-y-1.5">
        <label class="text-sm font-medium text-gray-700 dark:text-gray-300">
          {{ t('admin.accounts.grok.audioUploadLabel') }}
        </label>
        <div class="flex items-center gap-3">
          <button
            type="button"
            class="btn btn-secondary btn-sm shrink-0"
            :disabled="status === 'connecting'"
            @click="audioFileInput?.click()"
          >
            {{ t('admin.accounts.grok.chooseAudioFile') }}
          </button>
          <span class="min-w-0 truncate text-xs text-gray-500 dark:text-gray-400">
            {{
              uploadAudioName
                ? t('common.selectedFile', { name: uploadAudioName })
                : t('common.noFileSelected')
            }}
          </span>
          <input
            ref="audioFileInput"
            type="file"
            accept="audio/*,.wav,.mp3,.m4a,.ogg,.webm"
            class="hidden"
            :disabled="status === 'connecting'"
            @change="onAudioFileChange"
          />
        </div>
        <p class="text-xs text-gray-500 dark:text-gray-400">{{ t('admin.accounts.grok.audioUploadHint') }}</p>
      </div>

      <!-- Terminal Output -->
      <div class="group relative">
        <div
          ref="terminalRef"
          class="max-h-[240px] min-h-[120px] overflow-y-auto rounded-xl border border-gray-700 bg-gray-900 p-4 font-mono text-sm dark:border-gray-800 dark:bg-black"
        >
          <!-- Status Line -->
          <div v-if="status === 'idle'" class="flex items-center gap-2 text-gray-500">
            <Icon name="play" size="sm" :stroke-width="2" />
            <span>{{ t('admin.accounts.readyToTest') }}</span>
          </div>
          <div v-else-if="status === 'connecting'" class="flex items-center gap-2 text-yellow-400">
            <Icon name="refresh" size="sm" class="animate-spin" :stroke-width="2" />
            <span>{{ t('admin.accounts.connectingToApi') }}</span>
          </div>

          <!-- Output Lines -->
          <div v-for="(line, index) in outputLines" :key="index" class="whitespace-pre-wrap break-words" :class="line.class">
            {{ line.text }}
          </div>

          <!-- Streaming Content -->
          <div v-if="streamingContent" class="whitespace-pre-wrap break-words text-green-400">
            {{ streamingContent }}<span class="animate-pulse">_</span>
          </div>

          <!-- Result Status -->
          <div
            v-if="status === 'success'"
            class="mt-3 flex items-center gap-2 border-t border-gray-700 pt-3 text-green-400"
          >
            <Icon name="check" size="sm" :stroke-width="2" />
            <span role="status">{{ manualMode ? t('admin.accounts.manual.passed', { mode: testModeSummary }) : t('admin.accounts.testCompleted') }}</span>
          </div>
          <div
            v-else-if="status === 'error'"
            class="mt-3 flex items-center gap-2 border-t border-gray-700 pt-3 text-red-400"
          >
            <Icon name="x" size="sm" :stroke-width="2" />
            <span role="alert">{{ errorMessage }}</span>
          </div>
        </div>

        <!-- Copy Button -->
        <button
          v-if="outputLines.length > 0"
          @click="copyOutput"
          class="absolute right-2 top-2 rounded-lg bg-gray-800/80 p-1.5 text-gray-400 opacity-0 transition-all hover:bg-gray-700 hover:text-white group-hover:opacity-100"
          :title="t('admin.accounts.copyOutput')"
        >
          <Icon name="link" size="sm" :stroke-width="2" />
        </button>
      </div>

      <div v-if="generatedImages.length > 0" class="space-y-2">
        <div class="text-xs font-medium text-gray-600 dark:text-gray-300">
          {{ t('admin.accounts.imagePreview') }}
        </div>
        <div class="flex flex-wrap justify-center gap-3">
          <div
            v-for="(image, index) in generatedImages"
            :key="`${image.url}-${index}`"
            class="group/img relative cursor-pointer overflow-hidden rounded-xl border border-gray-200 bg-white shadow-sm transition hover:border-primary-300 hover:shadow-md dark:border-dark-500 dark:bg-dark-700"
            @click="previewImageUrl = image.url"
          >
            <img
              :src="image.url"
              :alt="t('admin.accounts.imagePreviewAlt', { index: index + 1 })"
              class="max-h-[360px] w-full object-contain"
            />
            <div class="absolute inset-0 flex items-center justify-center bg-black/0 transition-colors group-hover/img:bg-black/20">
              <Icon name="eye" size="lg" class="text-white opacity-0 drop-shadow-lg transition-opacity group-hover/img:opacity-100" :stroke-width="2" />
            </div>
            <div class="border-t border-gray-100 px-3 py-1.5 text-xs text-gray-500 dark:border-dark-500 dark:text-gray-300">
              {{ image.mimeType || 'image/*' }}
            </div>
          </div>
        </div>
      </div>

      <div v-if="generatedAudios.length > 0" class="space-y-2">
        <div class="text-xs font-medium text-gray-600 dark:text-gray-300">
          {{ t('admin.accounts.audioPreview') }}
        </div>
        <div
          v-for="(audio, index) in generatedAudios"
          :key="`audio-${index}`"
          class="rounded-xl border border-gray-200 bg-white p-3 dark:border-dark-500 dark:bg-dark-700"
        >
          <audio :src="audio.url" controls class="w-full" :type="audio.mimeType" />
          <div class="mt-1 text-xs text-gray-500 dark:text-gray-300">{{ audio.mimeType || 'audio/*' }}</div>
        </div>
      </div>

      <div v-if="generatedVideos.length > 0" class="space-y-2">
        <div class="text-xs font-medium text-gray-600 dark:text-gray-300">
          {{ t('admin.accounts.videoPreview') }}
        </div>
        <div
          v-for="(video, index) in generatedVideos"
          :key="`video-${index}`"
          class="overflow-hidden rounded-xl border border-gray-200 bg-black dark:border-dark-500"
        >
          <video :src="video.url" controls class="max-h-[360px] w-full" :type="video.mimeType" />
          <div class="border-t border-gray-100 bg-white px-3 py-1.5 text-xs text-gray-500 dark:border-dark-500 dark:bg-dark-700 dark:text-gray-300">
            {{ video.mimeType || 'video/*' }}
          </div>
        </div>
      </div>

      <!-- Image Lightbox -->
      <Teleport to="body">
        <Transition name="fade">
          <div
            v-if="previewImageUrl"
            class="fixed inset-0 z-[100] flex items-center justify-center bg-black/80 p-4"
            @click.self="previewImageUrl = ''"
          >
            <button
              class="absolute right-4 top-4 rounded-full bg-black/50 p-2 text-white transition-colors hover:bg-black/70"
              @click="previewImageUrl = ''"
            >
              <Icon name="x" size="lg" :stroke-width="2" />
            </button>
            <img
              :src="previewImageUrl"
              :alt="t('admin.accounts.imageLightboxAlt')"
              class="max-h-[90vh] max-w-[90vw] rounded-lg object-contain shadow-2xl"
            />
          </div>
        </Transition>
      </Teleport>

      <!-- Test Info -->
      <div class="flex items-center justify-between px-1 text-xs text-gray-500 dark:text-gray-400">
        <div class="flex items-center gap-3">
          <span class="flex items-center gap-1">
            <Icon name="grid" size="sm" :stroke-width="2" />
            {{ t('admin.accounts.testModel') }}
          </span>
        </div>
        <span class="flex items-center gap-1">
          <Icon name="chat" size="sm" :stroke-width="2" />
          {{ testModeSummary }}
        </span>
      </div>
    </div>

    <template #footer>
      <div class="flex justify-end gap-3">
        <button
          @click="handleClose"
          class="rounded-lg bg-gray-100 px-4 py-2 text-sm font-medium text-gray-700 transition-colors hover:bg-gray-200 dark:bg-dark-600 dark:text-gray-300 dark:hover:bg-dark-500"
        >
          {{ t('common.close') }}
        </button>
        <button
          @click="startTest"
          :disabled="!canStartTest"
          :class="[
            'flex items-center gap-2 rounded-lg px-4 py-2 text-sm font-medium transition-all',
            !canStartTest
              ? 'cursor-not-allowed bg-primary-400 text-white'
              : status === 'success'
                ? 'bg-green-500 text-white hover:bg-green-600'
                : status === 'error'
                  ? 'bg-orange-500 text-white hover:bg-orange-600'
                  : 'bg-primary-500 text-white hover:bg-primary-600'
          ]"
        >
          <Icon
            v-if="status === 'connecting'"
            name="refresh"
            size="sm"
            class="animate-spin"
            :stroke-width="2"
          />
          <Icon v-else-if="status === 'idle'" name="play" size="sm" :stroke-width="2" />
          <Icon v-else name="refresh" size="sm" :stroke-width="2" />
          <span>
            {{
              status === 'connecting'
                ? t('admin.accounts.testing')
                : status === 'idle'
                  ? t('admin.accounts.startTest')
                  : t('admin.accounts.retry')
            }}
          </span>
        </button>
      </div>
    </template>
  </BaseDialog>
</template>

<script setup lang="ts">
import { computed, ref, watch, nextTick, onBeforeUnmount, useId } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Select from '@/components/common/Select.vue'
import TextArea from '@/components/common/TextArea.vue'
import { Icon } from '@/components/icons'
import { useClipboard } from '@/composables/useClipboard'
import { buildApiUrl } from '@/api/client'
import { ADMIN_UI_REQUEST_HEADER } from '@/api/adminUIRequest'
import { adminAPI } from '@/api/admin'
import type { Account, ClaudeModel } from '@/types'

const { t } = useI18n()
const { copyToClipboard } = useClipboard()
const fieldId = useId()

interface OutputLine {
  text: string
  class: string
}

interface PreviewMedia {
  url: string
  mimeType?: string
}

const props = defineProps<{
  show: boolean
  account: Account | null
}>()

const emit = defineEmits<{
  (e: 'close'): void
}>()

const terminalRef = ref<HTMLElement | null>(null)
const status = ref<'idle' | 'connecting' | 'success' | 'error'>('idle')
const outputLines = ref<OutputLine[]>([])
const streamingContent = ref('')
const errorMessage = ref('')
const availableModels = ref<ClaudeModel[]>([])
const selectedModelId = ref('')
const testPrompt = ref('')
const loadingModels = ref(false)
const catalogFailed = ref(false)
let abortController: AbortController | null = null
const generatedImages = ref<PreviewMedia[]>([])
const generatedAudios = ref<PreviewMedia[]>([])
const generatedVideos = ref<PreviewMedia[]>([])
const previewImageUrl = ref('')
type TestMode = 'default' | 'compact' | 'pelican' | 'tihu' | 'text' | 'image' | 'video' | 'search' | 'tts' | 'stt' | 'realtime'
const testMode = ref<TestMode>('default')
const manualMode = computed(() => testMode.value === 'pelican' || testMode.value === 'tihu')
const expectedAnswer = ref('')
const utf8 = new TextEncoder()
const promptTooLong = computed(() => utf8.encode(testPrompt.value).length > 16384)
const answerTooLong = computed(() => utf8.encode(expectedAnswer.value).length > 1024)
const choices = ref('')
const typeSafeTihu = computed(() => props.account?.platform === 'typesafe' && testMode.value === 'tihu')
const typeSafePelican = computed(() => props.account?.platform === 'typesafe' && testMode.value === 'pelican')
const answerChoices = computed(() => choices.value.split('\n').map(line => line.trim()).filter(Boolean))
const validChoices = computed(() => {
  const items = answerChoices.value
  return items.length >= 2 && items.length <= 32 && new Set(items).size === items.length &&
    items.every(item => utf8.encode(item).length <= 128) && items.includes(expectedAnswer.value.trim())
})
const uploadImageDataURL = ref('')
const uploadImagePreview = ref('')
const uploadImageName = ref('')
const uploadAudioDataURL = ref('')
const uploadAudioName = ref('')
const imageFileInput = ref<HTMLInputElement | null>(null)
const audioFileInput = ref<HTMLInputElement | null>(null)
const isOpenAIAccount = computed(() => props.account?.platform === 'openai')
const isGrokAccount = computed(() => props.account?.platform === 'grok')
const textModels = computed(() => {
  const nonText = /(?:^|[-_/.\s])(?:image|imagen|imagine|video|veo|sora|audio|voice|tts|stt|asr|speech|transcribe|whisper|realtime|embedding|embeddings|embed|rerank|reranker|moderation|dall-e|cogview|cogvideo|seedream|seedance|wanx)(?:$|[-_/.\s\d])/i
  const mapping = props.account?.credentials?.model_mapping as Record<string, string> | undefined
  return availableModels.value.filter(m => ![m.id, m.type, mapping?.[m.id]].some(name => name && nonText.test(name)))
})
const onlyMediaModels = computed(() => availableModels.value.length > 0 && !textModels.value.length)
const grokTestModeOptions = computed(() => [
  { value: 'text', label: t('admin.accounts.grok.testModeText') },
  { value: 'image', label: t('admin.accounts.grok.testModeImage') },
  { value: 'video', label: t('admin.accounts.grok.testModeVideo') },
  { value: 'search', label: t('admin.accounts.grok.testModeSearch') },
  { value: 'tts', label: t('admin.accounts.grok.testModeTTS') },
  { value: 'stt', label: t('admin.accounts.grok.testModeSTT') },
  { value: 'realtime', label: t('admin.accounts.grok.testModeRealtime') }
])
const modeOptions = computed(() => [
  ...(isGrokAccount.value ? grokTestModeOptions.value : [{
    value: 'default',
    label: isOpenAIAccount.value ? t('admin.accounts.openai.testModeDefault') : t('admin.accounts.pelican.defaultMode')
  }]),
  ...(isOpenAIAccount.value ? [{ value: 'compact', label: t('admin.accounts.openai.testModeCompact') }] : []),
  { value: 'tihu', label: t('admin.accounts.manual.tihu'), disabled: !textModels.value.length },
  { value: 'pelican', label: t('admin.accounts.pelican.testMode'), disabled: !textModels.value.length }
])
const prioritizedGeminiModels = ['gemini-3.1-flash-image', 'gemini-2.5-flash-image', 'gemini-3.5-flash', 'gemini-2.5-flash', 'gemini-2.5-pro', 'gemini-3-flash-preview', 'gemini-3-pro-preview', 'gemini-2.0-flash']
const supportsGeminiImageTest = computed(() => {
  const modelID = selectedModelId.value.toLowerCase()
  if (!modelID.startsWith('gemini-') || !modelID.includes('-image')) return false

  return props.account?.platform === 'gemini' || props.account?.platform === 'antigravity'
})

const supportsOpenAIImageTest = computed(() => {
  const modelID = selectedModelId.value.toLowerCase()
  if (!modelID.startsWith('gpt-image-')) return false
  return props.account?.platform === 'openai'
})

const isGrokImageModel = (id: string) => {
  const modelID = id.toLowerCase()
  return (
    modelID === 'grok-imagine' ||
    modelID === 'grok-imagine-edit' ||
    modelID.startsWith('grok-imagine-image')
  )
}
const isGrokVideoModel = (id: string) => {
  const modelID = id.toLowerCase()
  return modelID.startsWith('grok-imagine-video') || modelID.startsWith('grok-video')
}
const isGrokTextModel = (id: string) => !isGrokImageModel(id) && !isGrokVideoModel(id)

const supportsGrokImageTest = computed(
  () => isGrokAccount.value && testMode.value === 'image'
)
const supportsGrokVideoTest = computed(
  () => isGrokAccount.value && testMode.value === 'video'
)

const supportsImageTest = computed(
  () => supportsGeminiImageTest.value || supportsOpenAIImageTest.value || supportsGrokImageTest.value
)

// Model select only when the mode needs a model.
const showModelSelect = computed(() => {
  if (manualMode.value) return true
  if (!isGrokAccount.value) return true
  return testMode.value === 'text' || testMode.value === 'image' || testMode.value === 'video'
})

const modelOptionsForMode = computed(() => {
  if (manualMode.value) return textModels.value
  if (!isGrokAccount.value) return availableModels.value
  if (testMode.value === 'image') {
    return availableModels.value.filter((m) => isGrokImageModel(m.id))
  }
  if (testMode.value === 'video') {
    return availableModels.value.filter((m) => isGrokVideoModel(m.id))
  }
  if (testMode.value === 'text') {
    return availableModels.value.filter((m) => isGrokTextModel(m.id))
  }
  return []
})

const supportsPromptInput = computed(() => {
  if (manualMode.value) return true
	if (!isGrokAccount.value) {
		return supportsImageTest.value
	}
	return (
		testMode.value === 'image' ||
		testMode.value === 'video' ||
		testMode.value === 'search' ||
		testMode.value === 'tts'
	)
})

const supportsImageUpload = computed(
  () => isGrokAccount.value && (testMode.value === 'image' || testMode.value === 'video')
)
const supportsAudioUpload = computed(() => isGrokAccount.value && testMode.value === 'stt')
const imageUploadLabel = computed(() =>
  testMode.value === 'video'
    ? t('admin.accounts.grok.videoFirstFrameLabel')
    : t('admin.accounts.grok.imageUploadLabel')
)

const imageUploadHint = computed(() =>
  testMode.value === 'video'
    ? t('admin.accounts.grok.videoFirstFrameHint')
    : t('admin.accounts.grok.imageUploadHint')
)

const readFileAsDataURL = (file: File): Promise<string> =>
  new Promise((resolve, reject) => {
    const reader = new FileReader()
    reader.onload = () => resolve(String(reader.result || ''))
    reader.onerror = () => reject(new Error(t('admin.accounts.grok.fileReadFailed')))
    reader.readAsDataURL(file)
  })

const onImageFileChange = async (event: Event) => {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  if (!file) {
    uploadImageDataURL.value = ''
    uploadImagePreview.value = ''
    uploadImageName.value = ''
    return
  }
  if (file.size > 6 * 1024 * 1024) {
    errorMessage.value = t('admin.accounts.grok.mediaTooLarge')
    status.value = 'error'
    input.value = ''
    return
  }
  try {
    const dataURL = await readFileAsDataURL(file)
    uploadImageDataURL.value = dataURL
    uploadImagePreview.value = dataURL
    uploadImageName.value = file.name
  } catch {
    uploadImageDataURL.value = ''
    uploadImagePreview.value = ''
    uploadImageName.value = ''
    errorMessage.value = t('admin.accounts.grok.fileReadFailed')
    status.value = 'error'
  }
}

const onAudioFileChange = async (event: Event) => {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  if (!file) {
    uploadAudioDataURL.value = ''
    uploadAudioName.value = ''
    return
  }
  if (file.size > 6 * 1024 * 1024) {
    errorMessage.value = t('admin.accounts.grok.mediaTooLarge')
    status.value = 'error'
    input.value = ''
    return
  }
  try {
    uploadAudioDataURL.value = await readFileAsDataURL(file)
    uploadAudioName.value = file.name
  } catch {
    uploadAudioDataURL.value = ''
    uploadAudioName.value = ''
    errorMessage.value = t('admin.accounts.grok.fileReadFailed')
    status.value = 'error'
  }
}

const clearMediaUploads = () => {
  uploadImageDataURL.value = ''
  uploadImagePreview.value = ''
  uploadImageName.value = ''
  uploadAudioDataURL.value = ''
  uploadAudioName.value = ''
  if (imageFileInput.value) imageFileInput.value.value = ''
  if (audioFileInput.value) audioFileInput.value.value = ''
}

const promptInputLabel = computed(() => {
  if (testMode.value === 'tihu') return t('admin.accounts.manual.prompt')
  if (testMode.value === 'pelican') {
		return t('admin.accounts.pelican.promptLabel')
	}
	if (supportsGrokVideoTest.value || testMode.value === 'video') {
		return t('admin.accounts.videoPromptLabel')
	}
	if (supportsImageTest.value || testMode.value === 'image') {
		return t('admin.accounts.imagePromptLabel')
	}
	if (testMode.value === 'search') {
		return t('admin.accounts.grok.searchQueryLabel')
	}
	if (testMode.value === 'tts') {
		return t('admin.accounts.grok.ttsTextLabel')
	}
	return t('admin.accounts.imagePromptLabel')
})

const promptInputPlaceholder = computed(() => {
  if (testMode.value === 'tihu') return ''
  if (testMode.value === 'pelican') {
		return t('admin.accounts.pelican.promptPlaceholder')
	}
	if (testMode.value === 'video') {
		return t('admin.accounts.videoPromptPlaceholder')
	}
	if (testMode.value === 'image' || supportsImageTest.value) {
		return t('admin.accounts.imagePromptPlaceholder')
	}
	if (testMode.value === 'search') {
		return t('admin.accounts.grok.searchQueryPlaceholder')
	}
	if (testMode.value === 'tts') {
		return t('admin.accounts.grok.ttsTextPlaceholder')
	}
	return ''
})

const promptInputHint = computed(() => {
  if (testMode.value === 'tihu') return t('admin.accounts.manual.tihuHint')
  if (testMode.value === 'pelican') {
		return t('admin.accounts.pelican.promptHint')
	}
	if (testMode.value === 'video') {
		return t('admin.accounts.videoTestHint')
	}
	if (testMode.value === 'image' || supportsImageTest.value) {
		return t('admin.accounts.imageTestHint')
	}
	if (testMode.value === 'search') {
		return t('admin.accounts.grok.searchTestHint')
	}
	if (testMode.value === 'tts') {
		return t('admin.accounts.grok.ttsTestHint')
	}
	if (testMode.value === 'stt') {
		return t('admin.accounts.grok.sttTestHint')
	}
	if (testMode.value === 'realtime') {
		return t('admin.accounts.grok.realtimeTestHint')
	}
	return ''
})

const testModeSummary = computed(() => {
  if (testMode.value === 'tihu') return t('admin.accounts.manual.tihu')
  if (testMode.value === 'pelican') return t('admin.accounts.pelican.testMode')
  if (testMode.value === 'compact') return t('admin.accounts.openai.testModeCompact')
  if (isGrokAccount.value) {
    switch (testMode.value) {
      case 'video':
        return t('admin.accounts.videoTestMode')
      case 'image':
        return t('admin.accounts.imageTestMode')
      case 'search':
        return t('admin.accounts.grok.searchTestMode')
      case 'tts':
        return t('admin.accounts.grok.ttsTestMode')
      case 'stt':
        return t('admin.accounts.grok.sttTestMode')
      case 'realtime':
        return t('admin.accounts.grok.realtimeTestMode')
      default:
        return t('admin.accounts.grok.textTestMode')
    }
  }
  if (supportsImageTest.value) return t('admin.accounts.imageTestMode')
  return t('admin.accounts.testPrompt')
})

const canStartTest = computed(() => {
  if (status.value === 'connecting') return false
  if (manualMode.value) {
    if (typeSafePelican.value || (typeSafeTihu.value && !validChoices.value)) return false
    return textModels.value.some(m => m.id === selectedModelId.value) && Boolean(testPrompt.value.trim()) && !promptTooLong.value &&
      (testMode.value !== 'tihu' || (Boolean(expectedAnswer.value.trim()) && !answerTooLong.value))
  }
  if (isGrokAccount.value) {
    if (
      testMode.value === 'search' ||
      testMode.value === 'tts' ||
      testMode.value === 'stt' ||
      testMode.value === 'realtime'
    ) {
      return true // standalone modes (prompt/model optional)
    }
    return Boolean(selectedModelId.value)
  }
  return Boolean(selectedModelId.value)
})

const sortTestModels = (models: ClaudeModel[]) => {
  const priorityMap = new Map(prioritizedGeminiModels.map((id, index) => [id, index]))

  return [...models].sort((a, b) => {
    const aPriority = priorityMap.get(a.id) ?? Number.MAX_SAFE_INTEGER
    const bPriority = priorityMap.get(b.id) ?? Number.MAX_SAFE_INTEGER
    if (aPriority !== bPriority) return aPriority - bPriority
    return 0
  })
}

// Load available models when modal opens
const applyDefaultPromptForMode = () => {
	if (!supportsPromptInput.value) return
	if (testPrompt.value.trim()) return
  if (testMode.value === 'tihu') {
    testPrompt.value = t('admin.accounts.manual.promptDefault')
    expectedAnswer.value = '17'
    if (typeSafeTihu.value) choices.value = '13\n15\n17\n19\n21'
  } else if (testMode.value === 'pelican') {
		testPrompt.value = t('admin.accounts.pelican.promptDefault')
	} else if (testMode.value === 'video') {
		testPrompt.value = t('admin.accounts.videoPromptDefault')
	} else if (testMode.value === 'image' || supportsImageTest.value) {
		testPrompt.value = t('admin.accounts.imagePromptDefault')
	} else if (testMode.value === 'search') {
		testPrompt.value = t('admin.accounts.grok.searchQueryDefault')
	} else if (testMode.value === 'tts') {
		testPrompt.value = t('admin.accounts.grok.ttsTextDefault')
	}
}

const pickDefaultModelForMode = () => {
  const opts = modelOptionsForMode.value
  if (!opts.length) {
    selectedModelId.value = ''
    return
  }
  if (opts.some((m) => m.id === selectedModelId.value)) return
  if (testMode.value === 'text') {
    const preferred =
      opts.find((m) => m.id.includes('grok-4.5')) ||
      opts.find((m) => m.id === 'grok') ||
      opts[0]
    selectedModelId.value = preferred.id
    return
  }
  selectedModelId.value = opts[0].id
}
let catalogVersion = 0

watch(testMode, () => {
  pickDefaultModelForMode()
  abortStream()
  resetState()
  clearMediaUploads()
  testPrompt.value = ''
  expectedAnswer.value = ''
  choices.value = ''
  applyDefaultPromptForMode()
})
watch(selectedModelId, () => {
  abortStream()
  resetState()
  clearMediaUploads()
  if (!manualMode.value) {
    testPrompt.value = ''
    applyDefaultPromptForMode()
  }
})
watch([testPrompt, expectedAnswer, choices], () => {
  if (status.value === 'success' || status.value === 'error') resetState()
})

const loadAvailableModels = async (version: number) => {
  if (!props.account) return

  loadingModels.value = true
  catalogFailed.value = false
  selectedModelId.value = '' // Reset selection before loading
  try {
    const models = await adminAPI.accounts.getAvailableModels(props.account.id)
    if (version !== catalogVersion) return
    availableModels.value = props.account.platform === 'gemini' || props.account.platform === 'antigravity'
      ? sortTestModels(models)
      : models
    // Default selection by platform
    if (availableModels.value.length > 0) {
      if (props.account.platform === 'gemini') {
        selectedModelId.value = availableModels.value[0].id
      } else {
        const preferred = props.account.platform === 'typesafe'
          ? availableModels.value.find(model => model.id === 'jev-latest')
          : availableModels.value.find(model => model.id.includes('sonnet'))
        selectedModelId.value = preferred?.id || availableModels.value[0].id
      }
    }
    if (isGrokAccount.value) pickDefaultModelForMode()
  } catch (error) {
    if (version !== catalogVersion) return
    console.error('Failed to load available models:', error)
    catalogFailed.value = true
    availableModels.value = []
    selectedModelId.value = ''
  } finally {
    if (version === catalogVersion) loadingModels.value = false
  }
}

const resetState = () => {
  status.value = 'idle'
  outputLines.value = []
  streamingContent.value = ''
  errorMessage.value = ''
  generatedImages.value = []
  generatedAudios.value = []
  generatedVideos.value = []
  previewImageUrl.value = ''
}

const handleClose = () => {
  abortStream()
  emit('close')
}

const abortStream = () => {
  if (abortController) {
    abortController.abort()
    abortController = null
  }
}
watch([() => props.show, () => props.account?.id, () => props.account?.platform], () => {
  const version = ++catalogVersion
  abortStream()
  resetState()
  clearMediaUploads()
  availableModels.value = []
  selectedModelId.value = ''
  testPrompt.value = ''
  expectedAnswer.value = ''
  testMode.value = isGrokAccount.value ? 'text' : 'default'
  if (props.show && props.account) void loadAvailableModels(version)
}, { immediate: true })

onBeforeUnmount(() => {
  ++catalogVersion
  abortStream()
})

const addLine = (text: string, className: string = 'text-gray-300') => {
  outputLines.value.push({ text, class: className })
  scrollToBottom()
}

const scrollToBottom = async () => {
  await nextTick()
  if (terminalRef.value) {
    terminalRef.value.scrollTop = terminalRef.value.scrollHeight
  }
}

const startTest = async () => {
  if (!props.account || !canStartTest.value) return

  resetState()
  status.value = 'connecting'
  addLine(t('admin.accounts.startingTestForAccount', { name: props.account.name }), 'text-blue-400')
  addLine(t('admin.accounts.testAccountTypeLabel', { type: props.account.type }), 'text-gray-400')
  if (isGrokAccount.value && !manualMode.value) {
    const modeLabel =
      grokTestModeOptions.value.find((o) => o.value === testMode.value)?.label || testMode.value
    addLine(t('admin.accounts.grok.selectedTestMode', { mode: modeLabel }), 'text-gray-400')
  }
  addLine('', 'text-gray-300')

  abortStream()

  abortController = new AbortController()
  const { signal } = abortController

  try {
    const requestBody: {
      model_id: string
      prompt: string
      mode?: string
      expected_answer?: string
      answer_choices?: string[]
      image_data_url?: string
      audio_data_url?: string
    } = {
      model_id: showModelSelect.value ? selectedModelId.value : '',
      prompt: supportsPromptInput.value ? testPrompt.value.trim() : ''
    }
    if (manualMode.value || isOpenAIAccount.value || (props.account.platform === 'anthropic' && ['oauth', 'apikey'].includes(props.account.type))) {
      requestBody.mode = testMode.value
    }
    if (testMode.value === 'tihu') requestBody.expected_answer = expectedAnswer.value.trim()
    if (typeSafeTihu.value) requestBody.answer_choices = answerChoices.value
    if (isGrokAccount.value && !manualMode.value) {
      // Always send explicit Grok mode. search/tts/stt/realtime are standalone
      // endpoints (no free-form model select). text/image/video use optional model.
      requestBody.mode = testMode.value
      if (
        testMode.value === 'search' ||
        testMode.value === 'tts' ||
        testMode.value === 'stt' ||
        testMode.value === 'realtime'
      ) {
        requestBody.model_id = ''
      }
      if (uploadImageDataURL.value && (testMode.value === 'image' || testMode.value === 'video')) {
        requestBody.image_data_url = uploadImageDataURL.value
      }
      if (uploadAudioDataURL.value && testMode.value === 'stt') {
        requestBody.audio_data_url = uploadAudioDataURL.value
      }
    }

    // Use the configured API base; EventSource does not support POST.
    const url = buildApiUrl(`/admin/accounts/${props.account.id}/test`)

    // Use fetch with streaming for SSE since EventSource doesn't support POST
    const response = await fetch(url, {
      method: 'POST',
      headers: {
        Authorization: `Bearer ${localStorage.getItem('auth_token')}`,
        'Content-Type': 'application/json',
        [ADMIN_UI_REQUEST_HEADER]: '1'
      },
      body: JSON.stringify(requestBody),
      signal
    })

    if (!response.ok) {
      throw new Error(`HTTP error! status: ${response.status}`)
    }

    const reader = response.body?.getReader()
    if (!reader) {
      throw new Error(t('admin.accounts.grok.noResponseBody'))
    }

    const decoder = new TextDecoder()
    let buffer = ''

    while (true) {
      const { done, value } = await reader.read()
      if (signal.aborted) return
      if (done) break

      buffer += decoder.decode(value, { stream: true })
      const lines = buffer.split('\n')
      buffer = lines.pop() || ''

      for (const line of lines) {
        if (line.startsWith('data: ')) {
          const jsonStr = line.slice(6).trim()
          if (jsonStr) {
            try {
              const event = JSON.parse(jsonStr)
              handleEvent(event)
            } catch (e) {
              console.error('Failed to parse SSE event:', e)
            }
          }
        }
      }
    }
    if (status.value === 'connecting') {
      throw new Error(t('admin.accounts.manual.incomplete'))
    }
  } catch (error: unknown) {
    if (signal.aborted) return
    if (error instanceof DOMException && error.name === 'AbortError') {
      status.value = 'idle'
      return
    }
    status.value = 'error'
    const msg = error instanceof Error ? error.message : t('common.unknownError')
    errorMessage.value = msg
    addLine(t('admin.accounts.errorPrefix', { message: msg }), 'text-red-400')
  }
}

const handleEvent = (event: {
  type: string
  text?: string
  model?: string
  success?: boolean
  error?: string
  image_url?: string
  audio_url?: string
  video_url?: string
  mime_type?: string
}) => {
  if (status.value !== 'connecting') return
  if (manualMode.value && ['image', 'audio', 'video'].includes(event.type)) return
  switch (event.type) {
    case 'test_start':
      addLine(t('admin.accounts.connectedToApi'), 'text-green-400')
      if (event.model) {
        addLine(t('admin.accounts.usingModel', { model: event.model }), 'text-cyan-400')
      }
      addLine(
        isGrokAccount.value
          ? testMode.value === 'video'
            ? t('admin.accounts.sendingVideoRequest')
            : testMode.value === 'image'
              ? t('admin.accounts.sendingImageRequest')
              : testMode.value === 'search'
                ? t('admin.accounts.grok.sendingSearchRequest')
                : testMode.value === 'tts'
                  ? t('admin.accounts.grok.sendingTTSRequest')
                  : testMode.value === 'stt'
                    ? t('admin.accounts.grok.sendingSTTRequest')
                    : testMode.value === 'realtime'
                      ? t('admin.accounts.grok.sendingRealtimeRequest')
                      : t('admin.accounts.sendingTestMessage')
          : supportsImageTest.value
            ? t('admin.accounts.sendingImageRequest')
            : t('admin.accounts.sendingTestMessage'),
        'text-gray-400'
      )
      addLine('', 'text-gray-300')
      addLine(t('admin.accounts.response'), 'text-yellow-400')
      break

    case 'content':
      if (event.text) {
        streamingContent.value += event.text
        scrollToBottom()
      }
      break

    case 'image':
      if (event.image_url) {
        generatedImages.value.push({
          url: event.image_url,
          mimeType: event.mime_type
        })
        addLine(t('admin.accounts.imageReceived', { count: generatedImages.value.length }), 'text-purple-300')
      }
      break

    case 'audio':
      if (event.audio_url) {
        generatedAudios.value.push({
          url: event.audio_url,
          mimeType: event.mime_type
        })
        addLine(t('admin.accounts.audioReceived', { count: generatedAudios.value.length }), 'text-purple-300')
      }
      break

    case 'video':
      if (event.video_url) {
        generatedVideos.value.push({
          url: event.video_url,
          mimeType: event.mime_type
        })
        addLine(t('admin.accounts.videoReceived', { count: generatedVideos.value.length }), 'text-purple-300')
      }
      break

    case 'status':
      if (event.text) {
        addLine(event.text, 'text-cyan-300')
      }
      break

    case 'test_complete':
      // Move streaming content to output lines
      if (streamingContent.value) {
        addLine(streamingContent.value, 'text-green-300')
        streamingContent.value = ''
      }
      if (event.success) {
        status.value = 'success'
      } else {
        status.value = 'error'
        errorMessage.value = event.error || t('admin.accounts.testFailed')
      }
      break

    case 'error':
      status.value = 'error'
      errorMessage.value = event.error || t('common.unknownError')
      if (streamingContent.value) {
        addLine(streamingContent.value, 'text-green-300')
        streamingContent.value = ''
      }
      break
  }
}

const copyOutput = () => {
  const text = outputLines.value.map((l) => l.text).join('\n')
  copyToClipboard(text, t('admin.accounts.outputCopied'))
}
</script>

<style>
.fade-enter-active,
.fade-leave-active {
  transition: opacity 0.2s ease;
}
.fade-enter-from,
.fade-leave-to {
  opacity: 0;
}
</style>
