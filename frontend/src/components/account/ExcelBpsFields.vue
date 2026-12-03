<template>
  <details class="border-t border-gray-200 dark:border-dark-600">
    <summary class="cursor-pointer py-3 font-medium">{{ t(`${prefix}.title`) }}</summary>
    <div class="space-y-3 pb-2 text-sm">
      <p class="input-hint">{{ t(`${prefix}.${bulk ? 'bulkHint' : 'scopeHint'}`) }}</p>
      <template v-for="(label, key) in excelBpsFlags" :key="key">
        <label v-if="bulk" class="flex flex-wrap items-center justify-between gap-2">
          {{ t(`${prefix}.${label}`) }}
          <select class="input w-auto" :name="key" :value="String(modelValue[key])" @change="changeFlag(key, $event)">
            <option value="undefined">{{ t(`${prefix}.unchanged`) }}</option>
            <option value="true">{{ t('common.enabled') }}</option>
            <option value="false">{{ t('common.disabled') }}</option>
          </select>
        </label>
        <label v-else class="flex min-h-11 cursor-pointer items-center gap-2">
          <input type="checkbox" :name="key" class="accent-primary-600" :checked="(modelValue[key] ?? base?.[key]) === true" @change="put({ [key]: ($event.target as HTMLInputElement).checked })" />
          {{ t(`${prefix}.${label}`) }}
        </label>
      </template>
      <label class="block">
        {{ t(`${prefix}.recoveryInterval`) }}
        <input class="input mt-1" type="number" name="openai_excel_bps_403_recovery_interval_minutes" min="1" max="10080" step="1" :value="recoveryInterval" :placeholder="bulk ? t(`${prefix}.unchanged`) : undefined" @change="setIntervalMinutes" />
      </label>
      <label v-if="bulk" class="flex min-h-11 cursor-pointer items-center gap-2">
        <input type="checkbox" :checked="modelValue.openai_excel_bps_models !== undefined" @change="($event.target as HTMLInputElement).checked ? put({ openai_excel_bps_models: [] }) : omit('openai_excel_bps_models')" />
        {{ t(`${prefix}.replaceModels`) }}
      </label>
      <label v-if="!bulk || modelValue.openai_excel_bps_models !== undefined" class="block">
        {{ t(`${prefix}.models`) }}
        <textarea class="input mt-1" name="openai_excel_bps_models" rows="2" :value="modelsText" spellcheck="false" autocapitalize="none" @change="setModels" />
      </label>
      <label class="block">
        {{ t(`${prefix}.group`) }}
        <select class="input mt-1" name="openai_excel_bps_recovery_group_id" :value="groupId" @change="setGroup('openai_excel_bps_recovery_group_id', $event)">
          <option v-if="bulk" value="">{{ t(`${prefix}.unchanged`) }}</option>
          <option value="0">{{ t(`${prefix}.noGroup`) }}</option>
          <option v-if="missingRecoveryGroup" :value="groupId">#{{ groupId }}</option>
          <option v-for="group in recoveryGroups" :key="group.id" :value="group.id">{{ group.name }} (#{{ group.id }})</option>
        </select>
      </label>
      <label v-if="bulk || moveOn403" class="block">
        {{ t(`${prefix}.moveTarget`) }}
        <select class="input mt-1" name="openai_excel_bps_403_target_group_id" :value="moveTarget" :required="!bulk && moveOn403" @change="setGroup('openai_excel_bps_403_target_group_id', $event)">
          <option value="" :disabled="!bulk">{{ t(`${prefix}.${bulk ? 'unchanged' : 'selectTarget'}`) }}</option>
          <option value="0">{{ t(`${prefix}.leaveAllGroups`) }}</option>
          <option v-if="missingMoveGroup" :value="moveTarget" disabled>#{{ moveTarget }} ({{ t(`${prefix}.unavailable`) }})</option>
          <option v-for="group in moveGroups" :key="group.id" :value="group.id">{{ group.name }} (#{{ group.id }})</option>
        </select>
      </label>
    </div>
  </details>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { useI18n } from 'vue-i18n'
import type { AdminGroup } from '@/types'
import { useAuthStore } from '@/stores/auth'
import { excelBpsFlags, type ExcelBpsFlag, type ExcelBpsPatch } from './excelBpsConfig'

const props = defineProps<{
  modelValue: ExcelBpsPatch
  base?: Record<string, unknown>
  bulk?: boolean
  groups: AdminGroup[]
}>()
const emit = defineEmits<{ 'update:modelValue': [patch: ExcelBpsPatch] }>()
const { t } = useI18n()
const prefix = 'admin.accounts.excelBps'
const modelsText = computed(() => {
  const models = props.modelValue.openai_excel_bps_models ?? props.base?.openai_excel_bps_models
  return Array.isArray(models) ? models.filter(m => typeof m === 'string').join('\n') : ''
})
const groupId = computed(() => props.modelValue.openai_excel_bps_recovery_group_id ?? (props.bulk ? '' : Number(props.base?.openai_excel_bps_recovery_group_id) || 0))
const recoveryGroups = computed(() => props.groups.filter(g => g.platform === 'openai'))
const missingRecoveryGroup = computed(() => Number(groupId.value) > 0 && !props.groups.some(g => g.id === Number(groupId.value)))
const recoveryInterval = computed(() => {
  if (props.modelValue.openai_excel_bps_403_recovery_interval_minutes !== undefined) return props.modelValue.openai_excel_bps_403_recovery_interval_minutes
  if (props.bulk) return ''
  const saved = props.base?.openai_excel_bps_403_recovery_interval_minutes
  return typeof saved === 'number' && Number.isInteger(saved) && saved >= 1 && saved <= 10080 ? saved : 60
})
const auth = useAuthStore()
const moveGroups = computed(() => props.groups.filter(g => g.status === 'active' && (g.platform === 'openai' || (g.platform === 'composite' && !auth.isSimpleMode))))
const moveOn403 = computed(() => (props.modelValue.openai_excel_bps_auto_move_on_403 ?? props.base?.openai_excel_bps_auto_move_on_403) === true)
const moveTarget = computed(() => {
  const id = props.modelValue.openai_excel_bps_403_target_group_id ?? (props.bulk ? undefined : props.base?.openai_excel_bps_403_target_group_id)
  return typeof id === 'number' && Number.isSafeInteger(id) && id >= 0 ? id : ''
})
const missingMoveGroup = computed(() => moveTarget.value !== '' && moveTarget.value > 0 && !moveGroups.value.some(g => g.id === moveTarget.value))

function put(change: ExcelBpsPatch) { emit('update:modelValue', { ...props.modelValue, ...change }) }
function omit(key: keyof ExcelBpsPatch) {
  const patch = { ...props.modelValue }
  delete patch[key]
  emit('update:modelValue', patch)
}
function changeFlag(key: ExcelBpsFlag, event: Event) {
  const value = (event.target as HTMLSelectElement).value
  if (value === 'undefined') omit(key)
  else put({ [key]: value === 'true' })
}
function setModels(event: Event) {
  const text = (event.target as HTMLTextAreaElement).value
  put({ openai_excel_bps_models: [...new Set(text.split(/[\n,]/).map(m => m.trim()).filter(Boolean))] })
}
function setIntervalMinutes(event: Event) {
  const input = event.target as HTMLInputElement
  if (input.value === '') {
    omit('openai_excel_bps_403_recovery_interval_minutes')
    input.value = String(recoveryInterval.value)
  } else {
    put({ openai_excel_bps_403_recovery_interval_minutes: input.valueAsNumber })
  }
}
function setGroup(key: 'openai_excel_bps_recovery_group_id' | 'openai_excel_bps_403_target_group_id', event: Event) {
  const value = (event.target as HTMLSelectElement).value
  if (value === '') omit(key)
  else put({ [key]: Number(value) })
}
</script>
