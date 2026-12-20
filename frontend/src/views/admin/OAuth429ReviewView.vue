<template>
  <AppLayout>
    <div class="app-page-scroll min-w-0 space-y-6 text-gray-900 dark:text-gray-100">
      <section class="card space-y-4 p-4 sm:p-6" aria-labelledby="oauth429-policy">
        <div class="flex flex-wrap items-baseline justify-between gap-2">
          <h2 id="oauth429-policy" class="text-lg font-semibold">{{ t('admin.oauth429.policy') }}</h2>
          <span v-if="config" class="text-sm tabular-nums">{{ t('admin.oauth429.revision', { n: config.revision }) }}</span>
        </div>
        <p v-if="loading" role="status">{{ t('admin.oauth429.loadPolicy') }}</p>
        <template v-else-if="!config">
          <p role="alert">{{ t('admin.oauth429.policyError') }}</p>
          <button type="button" class="btn btn-secondary min-h-11" @click="load">{{ t('admin.oauth429.reload') }}</button>
        </template>
        <form v-else aria-labelledby="oauth429-policy" class="space-y-5" @submit.prevent="save" @input="clearFeedback">
          <fieldset :disabled="saving || conflict" class="min-w-0 space-y-2">
            <legend class="font-medium">{{ t('admin.oauth429.thresholds') }}</legend>
            <label class="check"><input v-model="config.enabled" name="enabled" type="checkbox" />{{ t('admin.oauth429.enabled') }}</label>
            <p class="text-sm">{{ t('admin.oauth429.windowHelp') }}</p>
            <div class="grid gap-4 sm:grid-cols-2 xl:grid-cols-3">
              <label v-for="field in thresholds" :key="field.key" class="block text-sm">
                {{ t(`admin.oauth429.${field.key}`) }}
                <input v-model.number="config[field.key]" :name="field.key" class="input mt-1" type="number" inputmode="numeric" :min="field.min" :max="field.max" step="1" required />
              </label>
            </div>
          </fieldset>
          <fieldset :disabled="saving || conflict" class="min-w-0 space-y-2 border-t border-gray-200 pt-2 dark:border-dark-700">
            <legend class="pr-2 font-medium">{{ t('admin.oauth429.actions') }}</legend>
            <p class="text-sm">{{ t('admin.oauth429.proofHelp') }}</p>
            <label class="check"><input v-model="config.limit_concurrency" name="limit_concurrency" type="checkbox" />{{ t('admin.oauth429.limit_concurrency') }}</label>
            <label v-if="config.limit_concurrency" class="block max-w-md text-sm">
              {{ t('admin.oauth429.target') }}
              <input v-model.number="config.target_concurrency" name="target_concurrency" class="input mt-1" type="number" inputmode="numeric" min="1" step="1" required />
            </label>
            <label class="check"><input v-model="config.limit_models" name="limit_models" type="checkbox" />{{ t('admin.oauth429.limit_models') }}</label>
            <div v-if="config.limit_models" class="max-w-xl space-y-1">
              <label for="oauth429-models" class="text-sm">{{ t('admin.oauth429.models') }}</label>
              <textarea id="oauth429-models" ref="modelsInput" v-model="modelsText" name="allowed_models" class="input" rows="3" spellcheck="false" autocapitalize="none" required aria-describedby="oauth429-model-help" :aria-invalid="feedback === 'badModels'" />
              <p id="oauth429-model-help" class="text-sm">{{ t('admin.oauth429.modelHelp') }}</p>
            </div>
            <label class="check"><input v-model="config.remove_groups" name="remove_groups" type="checkbox" />{{ t('admin.oauth429.remove_groups') }}</label>
            <label v-if="config.remove_groups" class="block max-w-xl text-sm">
              {{ t('admin.oauth429.groups') }}
              <input ref="groupsInput" v-model="groupsText" name="group_ids" class="input mt-1" type="text" spellcheck="false" required :aria-invalid="feedback === 'badGroups'" />
            </label>
          </fieldset>
          <div class="flex flex-wrap items-center gap-3">
            <button type="submit" class="btn btn-primary min-h-11" :disabled="saving || conflict">{{ t(saving ? 'admin.oauth429.saving' : 'admin.oauth429.save') }}</button>
            <button v-if="conflict" type="button" class="btn btn-secondary min-h-11" @click="load">{{ t('admin.oauth429.reload') }}</button>
            <p v-if="feedback" :role="feedback === 'saved' ? 'status' : 'alert'">{{ t(`admin.oauth429.${feedback}`) }}</p>
          </div>
        </form>
      </section>
      <OAuth429History />
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import AppLayout from '@/components/layout/AppLayout.vue'
import { oauth429API, type OAuth429Config } from '@/api/admin/oauth429'
import OAuth429History from './OAuth429History.vue'

const { t } = useI18n()
const thresholds = [
  { key: 'min_samples', min: 20, max: 200 },
  { key: 'error_percent', min: 1, max: 100 },
  { key: 'rate_limit_percent', min: 1, max: 100 },
] as const
const config = ref<OAuth429Config>()
const modelsText = ref('')
const groupsText = ref('')
const modelsInput = ref<HTMLTextAreaElement>()
const groupsInput = ref<HTMLInputElement>()
const loading = ref(true)
const saving = ref(false)
const conflict = ref(false)
const feedback = ref('')

function apply(cfg: OAuth429Config) {
  config.value = { ...cfg }
  modelsText.value = (cfg.allowed_models ?? []).join('\n')
  groupsText.value = (cfg.group_ids ?? []).join(', ')
}
async function load() {
  loading.value = true
  feedback.value = ''
  try {
    apply(await oauth429API.getConfig())
    conflict.value = false
  } catch {
    config.value = undefined
  } finally {
    loading.value = false
  }
}
function clearFeedback() {
  if (!conflict.value) feedback.value = ''
}
async function save() {
  const cfg = config.value
  if (!cfg || saving.value || conflict.value) return
  if (thresholds.some(({ key, min, max }) => !Number.isInteger(cfg[key]) || cfg[key] < min || cfg[key] > max) ||
      (cfg.limit_concurrency && (!Number.isSafeInteger(cfg.target_concurrency) || cfg.target_concurrency < 1))) {
    feedback.value = 'badNumbers'
    return
  }
  const models = cfg.limit_models ? modelsText.value.split(/\r?\n/).map(s => s.trim()).filter(Boolean) : []
  if ((cfg.limit_models && models.length === 0) || models.length > 200 || new Set(models).size !== models.length || models.some(s => /[*?]/.test(s) || s.includes('\0') || new TextEncoder().encode(s).length > 256)) {
    feedback.value = 'badModels'
    modelsInput.value?.focus()
    return
  }
  const groups = cfg.remove_groups ? groupsText.value.split(/[,，]/).map(s => s.trim()).filter(Boolean) : []
  const ids = groups.map(Number)
  if ((cfg.remove_groups && groups.length === 0) || ids.length > 200 || new Set(ids).size !== ids.length || groups.some((s, i) => !/^\d+$/.test(s) || !Number.isSafeInteger(ids[i]) || ids[i] < 1)) {
    feedback.value = 'badGroups'
    groupsInput.value?.focus()
    return
  }
  saving.value = true
  feedback.value = ''
  try {
    apply(await oauth429API.saveConfig({ ...cfg, target_concurrency: cfg.limit_concurrency ? cfg.target_concurrency : 1, allowed_models: models, group_ids: ids }))
    feedback.value = 'saved'
  } catch (e) {
    conflict.value = (e as { status?: number } | null)?.status === 409
    feedback.value = conflict.value ? 'conflict' : 'saveError'
  } finally {
    saving.value = false
  }
}
onMounted(load)
</script>

<style scoped>
.check { @apply flex min-h-11 w-fit cursor-pointer items-center gap-2 text-sm; }
</style>
