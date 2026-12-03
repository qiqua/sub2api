<template>
  <AppLayout>
    <div class="app-page-scroll space-y-5">
      <header>
        <h2 class="text-lg font-semibold text-gray-900 dark:text-white">{{ t('admin.oauthImport.title') }}</h2>
        <p class="mt-1 text-sm text-gray-600 dark:text-dark-300">{{ t('admin.oauthImport.intro') }}</p>
      </header>
      <p v-if="!auth.isAdmin || denied" role="alert">{{ t('admin.oauthImport.denied') }}</p>
      <template v-else>
        <label class="block max-w-xs">
          <span class="input-label">{{ t('admin.oauthImport.platform') }}</span>
          <select v-model="platform" class="input" :disabled="saving || dirty">
            <option v-for="(label, key) in importPlatforms" :key="key" :value="key">{{ label }}</option>
          </select>
        </label>
        <p v-if="loading" role="status">{{ t('admin.oauthImport.loading') }}</p>
        <div v-else-if="!draft" class="space-y-3">
          <p role="alert">{{ error }}</p>
          <button type="button" class="btn btn-secondary" @click="load">{{ t('admin.oauthImport.retry') }}</button>
        </div>
        <form v-else class="card max-w-3xl p-4 sm:p-6" @submit.prevent="save">
          <fieldset class="min-w-0 space-y-6" :disabled="saving">
            <legend class="sr-only">{{ importPlatforms[platform] }} · {{ t('admin.oauthImport.title') }}</legend>
            <label class="flex items-center gap-3 font-medium">
              <input v-model="draft.enabled" type="checkbox" /> {{ t('admin.oauthImport.enabled') }}
            </label>
            <fieldset class="space-y-2">
              <legend class="font-semibold">{{ t('admin.oauthImport.schedule') }}</legend>
              <label class="flex items-center gap-3"><input v-model="draft.json_auto_schedule" type="checkbox" />{{ t('admin.oauthImport.jsonSchedule') }}</label>
              <label class="flex items-center gap-3"><input v-model="draft.two_fa_auto_schedule" type="checkbox" />{{ t('admin.oauthImport.twoFaSchedule') }}</label>
              <p class="text-sm text-gray-600 dark:text-dark-300">{{ t('admin.oauthImport.scheduleHint') }}</p>
            </fieldset>
            <fieldset class="space-y-2">
              <legend class="font-semibold">{{ t('admin.oauthImport.groups') }}</legend>
              <p v-if="!groups.length" class="text-sm">{{ t('admin.oauthImport.noGroups') }}</p>
              <div class="max-h-52 space-y-1 overflow-auto p-1">
                <label v-for="group in groups" :key="group.id" class="flex items-center gap-3 break-all py-1">
                  <input v-model="draft.group_ids" type="checkbox" :value="group.id" :disabled="draft.group_ids.length >= 100 && !draft.group_ids.includes(group.id)" />
                  {{ group.name }} (#{{ group.id }})
                </label>
                <label v-for="id in staleIds" :key="id" class="flex items-center gap-3 py-1">
                  <input v-model="draft.group_ids" type="checkbox" :value="id" />{{ t('admin.oauthImport.stale', { id }) }}
                </label>
              </div>
              <p v-if="staleIds.length" class="text-sm" role="status">{{ t('admin.oauthImport.staleHint') }}</p>
            </fieldset>
            <fieldset>
              <legend class="font-semibold">{{ t('admin.oauthImport.overrides') }}</legend>
              <p class="mb-3 text-sm text-gray-600 dark:text-dark-300">{{ t('admin.oauthImport.inherit') }}</p>
              <div class="grid gap-3 sm:grid-cols-2">
                <label v-for="field in numericFields" :key="field">
                  <span class="input-label">{{ t(`admin.oauthImport.${field}`) }}</span>
                  <input class="input" type="number" :value="draft[field] ?? ''" :min="field === 'priority' || field === 'rate_multiplier' ? 0 : 1" :max="field === 'rate_multiplier' ? undefined : 10000" :step="field === 'rate_multiplier' ? 'any' : 1" @input="setNumber(field, $event)" />
                </label>
              </div>
            </fieldset>
            <div>
              <label :for="`${uid}-models`" class="input-label">{{ t('admin.oauthImport.models') }}</label>
              <textarea :id="`${uid}-models`" v-model="modelText" class="input" rows="3" spellcheck="false" :aria-describedby="`${uid}-models-help`" />
              <p :id="`${uid}-models-help`" class="text-sm text-gray-600 dark:text-dark-300">{{ t('admin.oauthImport.modelsHint') }}</p>
            </div>
            <fieldset v-if="platform === 'openai'" class="space-y-2">
              <legend class="font-semibold">{{ t('admin.oauthImport.bps') }}</legend>
              <p class="text-sm text-gray-600 dark:text-dark-300">{{ t('admin.oauthImport.bpsHint') }}</p>
              <label class="flex items-center gap-3"><input v-model="draft.bps_enabled" type="checkbox" />{{ t('admin.oauthImport.bpsEnabled') }}</label>
              <div v-if="draft.bps_enabled" class="space-y-2">
                <label class="flex items-center gap-3"><input v-model="draft.bps_all_models" type="checkbox" />{{ t('admin.oauthImport.allModels') }}</label>
                <label v-if="!draft.bps_all_models" class="block"><span class="input-label">{{ t('admin.oauthImport.bpsModels') }}</span><textarea v-model="bpsModelText" class="input" rows="3" spellcheck="false" required /></label>
                <p v-if="needsBpsModels" class="text-sm">{{ t('admin.oauthImport.bpsScope') }}</p>
                <label class="flex items-center gap-3"><input v-model="draft.bps_image" type="checkbox" />{{ t('admin.oauthImport.image') }}</label>
                <label class="flex items-center gap-3"><input v-model="draft.bps_search" type="checkbox" />{{ t('admin.oauthImport.search') }}</label>
              </div>
            </fieldset>
            <p v-if="error" role="alert" class="text-sm text-red-700 dark:text-red-400">{{ error }}</p>
            <p v-if="dirty" class="text-sm">{{ t('admin.oauthImport.dirty') }}</p>
            <div class="flex flex-wrap gap-3">
              <button type="submit" class="btn btn-primary" :disabled="!dirty || needsBpsModels || !!staleIds.length">{{ saving ? t('admin.oauthImport.saving') : t('admin.oauthImport.save') }}</button>
              <button type="button" class="btn btn-secondary" :disabled="!dirty" @click="discard">{{ t('admin.oauthImport.discard') }}</button>
            </div>
          </fieldset>
        </form>
      </template>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, ref, shallowRef, useId, watch } from 'vue'
import AppLayout from '@/components/layout/AppLayout.vue'
import { getAll as getGroups } from '@/api/admin/groups'
import { getPolicy, importPlatforms, patchPolicy, type ImportPlatform, type OAuthImportPolicy } from '@/api/admin/oauthImportConfig'
import { useOAuthImportMessages } from '@/composables/useOAuthImportMessages'
import { useAppStore } from '@/stores/app'
import { useAuthStore } from '@/stores/auth'
import type { AdminGroup } from '@/types'
import { extractApiErrorMessage } from '@/utils/apiError'

const auth = useAuthStore()
const app = useAppStore()
const { t } = useOAuthImportMessages()
const uid = useId()
const platform = ref<ImportPlatform>('openai')
const original = shallowRef<OAuthImportPolicy>()
const draft = ref<OAuthImportPolicy>()
const modelText = ref('')
const bpsModelText = ref('')
const groups = shallowRef<AdminGroup[]>([])
const numericFields = ['concurrency', 'priority', 'load_factor', 'rate_multiplier'] as const
const loading = ref(true)
const saving = ref(false)
const denied = ref(false)
const error = ref('')
let request = 0

function discard() {
  if (!original.value) return
  draft.value = structuredClone(original.value)
  modelText.value = original.value.model_ids.join('\n')
  bpsModelText.value = original.value.bps_model_ids.join('\n')
  error.value = ''
}
function accept(policy: OAuthImportPolicy) {
  original.value = { ...policy, group_ids: policy.group_ids ?? [], model_ids: policy.model_ids ?? [], bps_model_ids: policy.bps_model_ids ?? [] }
  discard()
}
function setNumber(field: typeof numericFields[number], event: Event) {
  const input = event.target as HTMLInputElement
  if (draft.value) draft.value[field] = Number.isFinite(input.valueAsNumber) ? input.valueAsNumber : null
}
function lines(text: string) {
  return text.split('\n').map(line => line.trim()).filter(Boolean)
}
const changes = computed<Partial<OAuthImportPolicy>>(() => {
  if (!draft.value || !original.value) return {}
  const next = { ...draft.value, model_ids: lines(modelText.value), bps_model_ids: lines(bpsModelText.value) }
  const previous = original.value
  return Object.fromEntries(Object.entries(next).filter(([key, value]) => JSON.stringify(value) !== JSON.stringify(previous[key as keyof OAuthImportPolicy])))
})
const dirty = computed(() => Object.keys(changes.value).length > 0)
const staleIds = computed(() => draft.value?.group_ids.filter(id => !groups.value.some(group => group.id === id)) ?? [])
const needsBpsModels = computed(() => platform.value === 'openai' && draft.value?.bps_enabled && !draft.value.bps_all_models && !lines(bpsModelText.value).length)
function showError(err: unknown, fallback: string) {
  denied.value = typeof err === 'object' && err !== null && 'status' in err && err.status === 403
  error.value = extractApiErrorMessage(err, fallback)
}
async function load() {
  const version = ++request
  const selected = platform.value
  original.value = draft.value = undefined
  loading.value = true
  denied.value = false
  error.value = ''
  if (!auth.isAdmin) return
  try {
    const [policy, options] = await Promise.all([getPolicy(selected), getGroups(selected)])
    if (request !== version) return
    groups.value = options.filter(group => group.platform === selected && group.status === 'active')
    accept(policy)
  } catch (err) {
    if (request === version) showError(err, t('admin.oauthImport.loadError'))
  } finally {
    if (request === version) loading.value = false
  }
}
async function save() {
  if (!auth.isAdmin || denied.value || !dirty.value || saving.value || needsBpsModels.value || staleIds.value.length) return
  saving.value = true
  const version = request
  try {
    const policy = await patchPolicy(platform.value, changes.value)
    if (request !== version) return
    accept(policy)
    app.showSuccess(t('admin.oauthImport.saved'))
  } catch (err) {
    if (request === version) showError(err, t('admin.oauthImport.saveError'))
  } finally {
    saving.value = false
  }
}
watch([platform, () => auth.isAdmin], load, { immediate: true })
</script>
