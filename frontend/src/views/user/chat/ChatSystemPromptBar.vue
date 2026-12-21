<template>
  <div class="border-b border-gray-200 bg-gray-50/80 px-4 py-3 dark:border-dark-700 dark:bg-dark-800/70">
    <div class="mx-auto max-w-4xl space-y-2">
      <div class="flex flex-wrap items-center justify-between gap-2">
        <span class="text-xs font-semibold text-gray-700 dark:text-dark-200">
          {{ t('chatStudio.presets.title') }}
        </span>
        <div class="flex flex-wrap items-center gap-1.5">
          <button
            v-for="preset in allPresets"
            :key="preset.id"
            type="button"
            class="inline-flex items-center gap-1 rounded-full border border-gray-200 bg-white px-2.5 py-0.5 text-[11px] font-medium text-gray-700 transition hover:border-primary-400 hover:text-primary-600 dark:border-dark-600 dark:bg-dark-800 dark:text-dark-200"
            @click="emit('update:modelValue', preset.prompt)"
          >
            <span>{{ preset.title }}</span>
            <span
              v-if="!preset.builtIn"
              class="ml-0.5 text-gray-400 hover:text-red-500"
              @click.stop="emit('removeCustomPreset', preset.id)"
            >
              ×
            </span>
          </button>
        </div>
      </div>

      <textarea
        :value="modelValue"
        rows="2"
        :placeholder="t('chatStudio.presets.placeholder')"
        class="w-full rounded-xl border border-gray-200 bg-white px-3 py-2 text-xs text-gray-800 focus:border-primary-500 focus:outline-none dark:border-dark-700 dark:bg-dark-900 dark:text-dark-100"
        @input="onTextareaInput"
      />

      <div class="flex items-center justify-between gap-2">
        <div class="flex items-center gap-1.5">
          <input
            v-model="newPresetTitle"
            type="text"
            :placeholder="t('chatStudio.presets.saveNamePlaceholder')"
            class="rounded-lg border border-gray-200 bg-white px-2.5 py-1 text-xs text-gray-800 focus:border-primary-500 focus:outline-none dark:border-dark-700 dark:bg-dark-900 dark:text-dark-100"
          />
          <button
            type="button"
            :disabled="!newPresetTitle.trim() || !modelValue.trim()"
            class="rounded-lg bg-primary-600 px-2.5 py-1 text-xs font-medium text-white hover:bg-primary-500 disabled:opacity-40"
            @click="handleSavePreset"
          >
            {{ t('chatStudio.presets.savePreset') }}
          </button>
        </div>
        <button
          type="button"
          class="text-xs text-gray-500 hover:text-gray-800 dark:text-dark-400 dark:hover:text-white"
          @click="emit('collapse')"
        >
          {{ t('common.collapse') }}
        </button>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
/**
 * [INPUT]: 接收当前会话 systemPrompt 与用户自定义预设列表，依赖 ./presets 内置角色提示词字典
 * [OUTPUT]: 渲染可折叠系统提示词编辑栏与角色预设胶囊，派发提示词变更、新增/删除自定义预设与收起事件
 * [POS]: views/user/chat 的按需异步子组件，避免未展开系统提示词时首屏加载内置预设字典
 * [PROTOCOL]: Update this header on change, then check GEMINI.md
 */
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { BUILTIN_PROMPT_PRESETS } from './presets'
import type { PromptPreset } from './types'

const props = defineProps<{
  modelValue: string
  customPresets: PromptPreset[]
}>()

const emit = defineEmits<{
  'update:modelValue': [value: string]
  saveCustomPreset: [title: string]
  removeCustomPreset: [id: string]
  collapse: []
}>()

const { t } = useI18n()
const newPresetTitle = ref('')

const allPresets = computed<PromptPreset[]>(() => [...BUILTIN_PROMPT_PRESETS, ...props.customPresets])

function onTextareaInput(e: Event) {
  emit('update:modelValue', (e.target as HTMLTextAreaElement).value)
}

function handleSavePreset() {
  const title = newPresetTitle.value.trim()
  if (!title || !props.modelValue.trim()) return
  emit('saveCustomPreset', title)
  newPresetTitle.value = ''
}
</script>
