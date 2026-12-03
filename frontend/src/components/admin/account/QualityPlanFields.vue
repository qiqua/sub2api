<template>
  <div class="col-span-full min-w-0 space-y-3">
    <div>
      <label :for="`${id}-mode`" class="input-label">{{ t('admin.qualityPlan.mode') }}</label>
      <select :id="`${id}-mode`" v-model="mode" name="test-mode" class="input cursor-pointer" :aria-describedby="`${id}-cost`">
        <option value="connection">{{ t('admin.qualityPlan.connection') }}</option>
        <option value="quality">{{ t('admin.qualityPlan.quality') }}</option>
      </select>
      <p :id="`${id}-cost`" class="input-hint">{{ t('admin.qualityPlan.cost') }}</p>
    </div>
    <template v-if="modelValue">
      <div class="quality-grid">
        <div>
          <label :for="`${id}-action`" class="input-label">{{ t('admin.qualityPlan.action') }}</label>
          <select :id="`${id}-action`" v-model="action" name="quality-action" class="input cursor-pointer">
            <option v-for="choice in actions" :key="choice" :value="choice">{{ t(`admin.qualityPlan.${choice}`) }}</option>
          </select>
        </div>
        <div>
          <label :for="`${id}-version`" class="input-label">{{ t('admin.qualityPlan.version') }}</label>
          <input :id="`${id}-version`" class="input" :value="modelValue.quiz_version" readonly />
        </div>
      </div>
      <p v-if="action !== 'enable_bps'" class="input-hint">{{ t(`admin.qualityPlan.${action}Help`) }}</p>
      <QualityBPSPolicyPanel v-if="action === 'enable_bps'" v-model="bps" @valid="bpsValid = $event" />
      <template v-if="scoped">
        <div>
          <label :for="`${id}-model`" class="input-label">{{ t('admin.qualityPlan.models') }}</label>
          <p :id="`${id}-models-help`" class="mb-2 text-xs text-gray-600 dark:text-gray-300">{{ t('admin.qualityPlan.modelsHelp') }}</p>
          <div class="flex flex-wrap gap-2">
            <input :id="`${id}-model`" v-model="pendingModel" :list="`${id}-suggestions`" name="evidence-model"
              class="input min-w-0 flex-[1_1_12rem]" autocomplete="off" spellcheck="false"
              :aria-invalid="Boolean(modelError)" :aria-describedby="`${id}-models-help ${id}-models-feedback`"
              @keydown.enter.prevent="addModel" />
            <datalist :id="`${id}-suggestions`">
              <option v-for="option in suggestions" :key="option.value" :value="option.value">{{ option.label }}</option>
            </datalist>
            <button type="button" class="btn btn-secondary min-h-11" :disabled="!canAddModel" @click="addModel">{{ t('admin.qualityPlan.add') }}</button>
          </div>
          <p :id="`${id}-models-feedback`" class="input-hint" aria-live="polite">{{ modelError ? t(`admin.qualityPlan.${modelError}`) : '' }}</p>
          <ul v-if="models.length" class="mt-2 flex flex-wrap gap-2">
            <li v-for="model in models" :key="model" class="max-w-full">
              <button type="button" class="btn btn-secondary min-h-11 max-w-full gap-2 text-left" :aria-label="t('admin.qualityPlan.remove', { model })"
                @click="patch({ selected_models: models.filter(item => item !== model) })">
                <span class="min-w-0 [overflow-wrap:anywhere]">{{ model }}</span><span aria-hidden="true">×</span>
              </button>
            </li>
          </ul>
        </div>
        <fieldset v-if="action === 'group'" class="min-w-0" :aria-describedby="`${id}-groups-feedback`">
          <legend class="input-label">{{ t('admin.qualityPlan.groups') }}</legend>
          <div class="grid max-h-48 overflow-y-auto sm:grid-cols-2">
            <label v-for="option in groups" :key="option.value" class="flex min-h-11 min-w-0 cursor-pointer items-center gap-2 text-sm">
              <input type="checkbox" name="target-group" :value="option.value" :checked="groupIds.includes(option.value)"
                @change="toggleGroup(option.value, ($event.target as HTMLInputElement).checked)" />
              <span class="[overflow-wrap:anywhere]">{{ option.label }}</span>
            </label>
          </div>
          <p :id="`${id}-groups-feedback`" class="input-hint" aria-live="polite">{{ groupError ? t(`admin.qualityPlan.${groupError}`) : '' }}</p>
        </fieldset>
      </template>
      <template v-if="quarantine">
        <div class="quality-grid">
          <div>
            <label :for="`${id}-failures`" class="input-label">{{ t('admin.qualityPlan.failures') }}</label>
            <input :id="`${id}-failures`" name="failure-threshold" class="input" type="number" min="1" max="1000" step="1" required
              :value="modelValue.failure_threshold || ''" :aria-invalid="!validCount(modelValue.failure_threshold)"
              :aria-describedby="`${id}-range`" @input="patch({ failure_threshold: numberValue($event) })" />
          </div>
          <div v-if="modelValue.auto_restore">
            <label :for="`${id}-passes`" class="input-label">{{ t('admin.qualityPlan.passes') }}</label>
            <input :id="`${id}-passes`" name="pass-threshold" class="input" type="number" min="1" max="1000" step="1" required
              :value="modelValue.pass_threshold || ''" :aria-invalid="!validCount(modelValue.pass_threshold)"
              :aria-describedby="`${id}-range`" @input="patch({ pass_threshold: numberValue($event) })" />
          </div>
        </div>
        <p :id="`${id}-range`" class="input-hint">{{ t('admin.qualityPlan.thresholdRange') }} {{ t('admin.qualityPlan.streaks') }}</p>
        <label class="flex min-h-11 cursor-pointer items-center gap-2 text-sm">
          <input type="checkbox" name="auto-restore" :checked="modelValue.auto_restore" :aria-describedby="`${id}-conflict`"
            @change="setRestore(($event.target as HTMLInputElement).checked)" />
          {{ t('admin.qualityPlan.autoRestore') }}
        </label>
        <p :id="`${id}-conflict`" class="input-hint">
          <template v-if="scoped && modelValue.auto_restore">{{ t('admin.qualityPlan.scopedRestore') }} </template>
          {{ t('admin.qualityPlan.conflict') }}
        </p>
      </template>
    </template>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, useId, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { SelectOption } from '@/components/common/Select.vue'
import type { AccountQualityConfig } from '@/types/accountQuality'
import { defaultQualityBPSPolicy, type QualityBPSPolicy } from '@/api/admin/qualityBPSPolicy'
import QualityBPSPolicyPanel from './QualityBPSPolicyPanel.vue'

const props = withDefaults(defineProps<{
  modelValue: AccountQualityConfig | null
  modelOptions?: SelectOption[]
  groupOptions?: { value: number; label: string }[]
  modelId?: string
}>(), { modelOptions: () => [], groupOptions: () => [], modelId: '' })
const emit = defineEmits<{
  'update:modelValue': [value: AccountQualityConfig | null]
  valid: [value: boolean]
}>()
const { t } = useI18n()
const id = useId()
const actions = ['observe', 'model', 'group', 'pause', 'enable_bps'] as const
const defaults: AccountQualityConfig = { quiz_version: 'quiz-v1', action: 'observe', failure_threshold: 3, pass_threshold: 2, auto_restore: false }
const limit = 64
const pendingModel = ref('')
const bpsValid = ref(false)
const mode = computed({
  get: () => props.modelValue ? 'quality' : 'connection',
  set: (value: string) => emit('update:modelValue', value === 'quality' ? { ...defaults } : null),
})
const action = computed({
  get: () => props.modelValue?.action ?? 'observe',
  set: (value: AccountQualityConfig['action']) => {
    const isQuarantine = value === 'model' || value === 'group' || value === 'pause'
    patch(isQuarantine ? { action: value } : { ...defaults, action: value })
  },
})
const scoped = computed(() => action.value === 'group' || action.value === 'pause')
const quarantine = computed(() => scoped.value || action.value === 'model')
watch([action, mode], () => { pendingModel.value = ''; bpsValid.value = false }, { flush: 'sync' })
const bps = computed({
  get: () => props.modelValue?.bps ?? defaultQualityBPSPolicy(),
  set: (value: QualityBPSPolicy) => patch({ bps: value }),
})

const encoder = new TextEncoder()
function validModel(value: string) {
  return value.length > 0 && encoder.encode(value).length <= 100 && !/[\s*?\p{Cc}]/u.test(value)
}
function validGroup(id: number) { return Number.isSafeInteger(id) && id > 0 }
function validCount(value: number) { return Number.isInteger(value) && value >= 1 && value <= 1000 }
function numberValue(event: Event) { return (event.target as HTMLInputElement).valueAsNumber || 0 }
function sortedModels(values: string[]) { return [...new Set(values.filter(validModel))].sort() }
function sortedGroups(values: number[]) { return [...new Set(values.filter(validGroup))].sort((a, b) => a - b) }
const models = computed(() => sortedModels(props.modelValue?.selected_models ?? []))
const groupIds = computed(() => sortedGroups(props.modelValue?.group_ids ?? []))
const suggestions = computed(() => {
  const values = new Map<string, string>()
  if (validModel(props.modelId)) values.set(props.modelId, props.modelId)
  for (const option of props.modelOptions) {
    if (!option.disabled && typeof option.value === 'string' && validModel(option.value)) values.set(option.value, option.label)
  }
  return [...values].map(([value, label]) => ({ value, label }))
})
const groups = computed(() => {
  const values = new Map(groupIds.value.map(value => [value, t('admin.qualityPlan.groupFallback', { id: value })]))
  for (const { value, label } of props.groupOptions) if (validGroup(value)) values.set(value, label)
  return [...values].map(([value, label]) => ({ value, label }))
})

function patch(changes: Partial<AccountQualityConfig>) {
  if (!props.modelValue) return
  const next = { ...props.modelValue, ...changes }
  if (next.action === 'group' || next.action === 'pause') next.selected_models = sortedModels(next.selected_models ?? [])
  else delete next.selected_models
  if (next.action === 'group') next.group_ids = sortedGroups(next.group_ids ?? [])
  else delete next.group_ids
  if (next.action === 'enable_bps') {
    const policy = next.bps ?? defaultQualityBPSPolicy()
    next.bps = { ...policy, models: [...(policy.models ?? [])] }
  } else delete next.bps
  emit('update:modelValue', next)
}
const candidate = computed(() => pendingModel.value.trim())
const canAddModel = computed(() => validModel(candidate.value) && (models.value.length < limit || models.value.includes(candidate.value)))
function addModel() {
  if (!canAddModel.value) return
  patch({ selected_models: [...models.value, candidate.value] })
  pendingModel.value = ''
}
function toggleGroup(value: number, checked: boolean) {
  patch({ group_ids: checked ? [...groupIds.value, value] : groupIds.value.filter(id => id !== value) })
}
function setRestore(enabled: boolean) {
  const count = props.modelValue?.pass_threshold ?? defaults.pass_threshold
  patch({ auto_restore: enabled, pass_threshold: validCount(count) ? count : defaults.pass_threshold })
}
const modelError = computed(() => {
  if (!scoped.value) return ''
  if (models.value.length > limit) return 'limit'
  if (candidate.value) {
    if (!validModel(candidate.value)) return 'modelFormat'
    return canAddModel.value ? 'pending' : 'limit'
  }
  return models.value.length ? '' : 'modelsRequired'
})
const groupError = computed(() => {
  if (action.value !== 'group') return ''
  if (!groups.value.length) return 'noGroups'
  if (groupIds.value.length > limit) return 'limit'
  return groupIds.value.length ? '' : 'groupsRequired'
})
const valid = computed(() => {
  const q = props.modelValue
  if (!q) return true
  if (q.quiz_version !== 'quiz-v1' || !actions.includes(q.action)) return false
  if (!validCount(q.failure_threshold) || !validCount(q.pass_threshold)) return false
  if (q.action === 'enable_bps') return bpsValid.value
  return !modelError.value && !groupError.value
})
watch(valid, value => emit('valid', value), { immediate: true })
</script>

<style scoped>
.quality-grid {
  display: grid;
  gap: 0.75rem;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 13rem), 1fr));
}
</style>
