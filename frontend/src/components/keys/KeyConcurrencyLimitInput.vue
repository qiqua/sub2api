<template>
  <div>
    <label v-if="!labelledBy" :for="id" class="input-label">{{ t('keys.concurrencyLimit') }}</label>
    <input
      :id="id"
      ref="input"
      v-model="value"
      name="concurrency_limit"
      type="text"
      inputmode="numeric"
      pattern="[0-9]+"
      required
      class="input"
      :aria-labelledby="labelledBy"
      :aria-describedby="showError ? `${id}-hint ${id}-error` : `${id}-hint`"
      :aria-invalid="showError"
      @blur="touched = true"
      @invalid="touched = true"
    />
    <p :id="`${id}-hint`" class="input-hint">{{ t('keys.concurrencyLimitHint') }}</p>
    <p v-if="showError" :id="`${id}-error`" class="mt-1 text-sm text-red-600 dark:text-red-400">
      {{ t('keys.invalidConcurrencyLimit', { max: MAX_KEY_CONCURRENCY_LIMIT }) }}
    </p>
  </div>
</template>

<script setup lang="ts">
import { computed, ref, watchEffect } from 'vue'
import { useI18n } from 'vue-i18n'
import { MAX_KEY_CONCURRENCY_LIMIT, parseKeyConcurrencyLimit } from '@/utils/keyConcurrencyLimit'

defineProps<{ id: string; labelledBy?: string }>()
const value = defineModel<string>({ required: true })
const { t } = useI18n()
const input = ref<HTMLInputElement | null>(null)
const touched = ref(false)
const invalid = computed(() => parseKeyConcurrencyLimit(value.value) === undefined)
const showError = computed(() => touched.value && invalid.value)

watchEffect(() => {
  input.value?.setCustomValidity(invalid.value
    ? t('keys.invalidConcurrencyLimit', { max: MAX_KEY_CONCURRENCY_LIMIT }) : '')
})
</script>
