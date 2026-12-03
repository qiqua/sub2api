<template>
  <div class="min-w-0 space-y-4 text-sm text-gray-700 dark:text-gray-300">
    <fieldset class="min-w-0">
      <legend class="input-label">{{ t('admin.qualityBPS.triggers') }}</legend>
      <div class="trigger-grid">
        <label class="block">
          {{ t('admin.qualityBPS.failures') }}
          <input name="failure_threshold" class="input mt-1" type="number" inputmode="numeric" min="0" max="100" step="1" required
            :value="displayNumber(modelValue.failure_threshold)" :aria-invalid="!validFailures || noTrigger" :aria-describedby="`${id}-triggers`"
            @input="setNumber('failure_threshold', $event)" />
        </label>
        <label class="block">
          {{ t('admin.qualityBPS.usage') }}
          <input name="usage_percent" class="input mt-1" type="number" inputmode="decimal" min="0" max="100" step="any" required
            :value="displayNumber(modelValue.usage_percent)" :aria-invalid="!validUsage || noTrigger" :aria-describedby="`${id}-triggers`"
            @input="setNumber('usage_percent', $event)" />
        </label>
      </div>
      <p :id="`${id}-triggers`" class="input-hint">{{ t('admin.qualityBPS.triggerHelp') }}</p>
      <label class="check-row">
        <input name="require_all" type="checkbox" :checked="modelValue.require_all" :disabled="!bothTriggers" @change="setCheck('require_all', $event)" />
        {{ t('admin.qualityBPS.requireAll') }}
      </label>
    </fieldset>

    <fieldset class="min-w-0">
      <legend class="input-label">{{ t('admin.qualityBPS.scope') }}</legend>
      <label class="check-row">
        <input name="all_models" type="checkbox" :checked="modelValue.all_models" @change="setScope" />
        {{ t('admin.qualityBPS.allModels') }}
      </label>
      <label v-if="!modelValue.all_models" class="block">
        {{ t('admin.qualityBPS.models') }}
        <textarea v-model="modelText" name="models" class="input mt-1" rows="3" required spellcheck="false" autocorrect="off" autocapitalize="none"
          :aria-invalid="!validScope" :aria-describedby="`${id}-models`" />
      </label>
      <p v-if="!modelValue.all_models" :id="`${id}-models`" class="input-hint">{{ t('admin.qualityBPS.modelHelp') }}</p>
    </fieldset>

    <fieldset class="min-w-0">
      <legend class="input-label">{{ t('admin.qualityBPS.recovery') }}</legend>
      <label class="check-row">
        <input name="auto_restore" type="checkbox" :checked="modelValue.auto_restore" @change="setCheck('auto_restore', $event)" />
        {{ t('admin.qualityBPS.restore') }}
      </label>
      <template v-if="modelValue.auto_restore || !validPasses">
        <label class="block">
          {{ t('admin.qualityBPS.passes') }}
          <input name="pass_threshold" class="input mt-1" type="number" inputmode="numeric" min="1" max="100" step="1" required
            :value="displayNumber(modelValue.pass_threshold)" :aria-invalid="!validPasses" @input="setNumber('pass_threshold', $event)" />
        </label>
        <label v-if="modelValue.auto_restore && modelValue.usage_percent > 0 && !(bothTriggers && modelValue.require_all)" class="check-row">
          <input name="hold_on_usage" type="checkbox" :checked="modelValue.hold_on_usage" @change="setCheck('hold_on_usage', $event)" />
          {{ t('admin.qualityBPS.hold') }}
        </label>
      </template>
    </fieldset>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, toRaw, useId, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import type { QualityBPSPolicy } from '@/api/admin/qualityBPSPolicy'

const props = defineProps<{ modelValue: QualityBPSPolicy }>()
const emit = defineEmits<{
  'update:modelValue': [value: QualityBPSPolicy]
  valid: [value: boolean]
}>()
const { t } = useI18n()
const id = useId()

function patch(changes: Partial<QualityBPSPolicy>) {
  emit('update:modelValue', { ...props.modelValue, ...changes })
}
function displayNumber(value: number) {
  return Number.isFinite(value) ? value : ''
}
function setNumber(key: 'failure_threshold' | 'usage_percent' | 'pass_threshold', event: Event) {
  patch({ [key]: (event.target as HTMLInputElement).valueAsNumber })
}
function setCheck(key: 'auto_restore' | 'require_all' | 'hold_on_usage', event: Event) {
  patch({ [key]: (event.target as HTMLInputElement).checked })
}

const draft = ref((props.modelValue.models ?? []).join('\n'))
const parsed = computed(() => [...new Set(draft.value.split(/[,\n]/).map(id => id.trim()).filter(Boolean))])
let emittedModels: string[] | undefined
// Parent echoes must not erase a trailing separator or the draft hidden by “all models”.
watch(() => props.modelValue.models, models => {
  if (toRaw(models) !== emittedModels) draft.value = (models ?? []).join('\n')
})
const modelText = computed({
  get: () => draft.value,
  set: (text: string) => {
    draft.value = text
    emittedModels = parsed.value
    patch({ models: emittedModels })
  },
})
function setScope(event: Event) {
  const all = (event.target as HTMLInputElement).checked
  emittedModels = all ? [] : parsed.value
  patch({ all_models: all, models: emittedModels })
}

const encoder = new TextEncoder()
const validScope = computed(() => {
  if (props.modelValue.all_models) return true
  const models = props.modelValue.models ?? []
  return models.length >= 1 && models.length <= 50 && models.every(model =>
    model.length > 0 && !/[\s*?\p{Cc}]/u.test(model) && encoder.encode(model).length <= 100,
  )
})
function validCount(value: number, min: number) {
  return Number.isInteger(value) && value >= min && value <= 100
}
const validFailures = computed(() => validCount(props.modelValue.failure_threshold, 0))
const validUsage = computed(() => Number.isFinite(props.modelValue.usage_percent) && props.modelValue.usage_percent >= 0 && props.modelValue.usage_percent <= 100)
const validPasses = computed(() => validCount(props.modelValue.pass_threshold, 1))
const noTrigger = computed(() => props.modelValue.failure_threshold === 0 && props.modelValue.usage_percent === 0)
const bothTriggers = computed(() => props.modelValue.failure_threshold > 0 && props.modelValue.usage_percent > 0)
watch(() => props.modelValue, () => {
  emit('valid', validFailures.value && validUsage.value && !noTrigger.value && validPasses.value && validScope.value)
}, { immediate: true, deep: true })
</script>

<style scoped>
.trigger-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 13rem), 1fr));
  gap: 0.75rem;
}
.check-row {
  @apply flex min-h-12 cursor-pointer items-center gap-2;
}
</style>
