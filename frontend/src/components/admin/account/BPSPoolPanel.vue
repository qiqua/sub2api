<template>
  <section :aria-labelledby="`${id}-title`" class="min-w-0 space-y-4 rounded-lg border border-gray-200 p-4 text-sm text-gray-800 dark:border-dark-600 dark:text-gray-100">
    <header class="flex flex-wrap items-center justify-between gap-3">
      <h3 :id="`${id}-title`" class="font-semibold">{{ t('admin.bpsPool.title') }}</h3>
      <div v-if="view && !editing && !confirmDelete" class="flex flex-wrap gap-2">
        <button ref="editButton" type="button" class="btn btn-secondary btn-sm" data-action="edit" :disabled="!!busy" @click="startEdit">
          {{ t(view.config ? 'admin.bpsPool.edit' : 'admin.bpsPool.create') }}
        </button>
        <button v-if="view.config" type="button" class="btn btn-secondary btn-sm" data-action="delete" :disabled="!!busy" @click="requestDelete">
          {{ t('admin.bpsPool.deletePool') }}
        </button>
      </div>
    </header>

    <p v-if="!view && busy === 'load'" role="status">{{ t('admin.bpsPool.loading') }}</p>
    <div v-if="error" class="flex flex-wrap items-center gap-2">
      <p role="alert" class="text-red-700 dark:text-red-300">{{ t(`admin.bpsPool.${error}`) }}</p>
      <button v-if="error === 'loadError'" type="button" class="btn btn-secondary btn-sm" data-action="reload" :disabled="!!busy" @click="load">
        {{ t('admin.bpsPool.retry') }}
      </button>
    </div>

    <template v-if="view">
      <p v-if="!view.config && !editing">{{ t('admin.bpsPool.empty') }}</p>
      <div v-if="confirmDelete" class="space-y-2">
        <p>{{ t('admin.bpsPool.confirmDelete') }}</p>
        <div class="flex flex-wrap gap-2">
          <button ref="keepButton" type="button" class="btn btn-secondary btn-sm" data-action="keep" :disabled="!!busy" @click="cancel">{{ t('admin.bpsPool.keep') }}</button>
          <button type="button" class="btn btn-danger btn-sm" data-action="confirm-delete" :disabled="!!busy" @click="removePool">
            {{ t(busy === 'delete' ? 'admin.bpsPool.deleting' : 'admin.bpsPool.deletePool') }}
          </button>
        </div>
      </div>

      <div v-if="editing" class="space-y-4" @keydown.enter.prevent.stop="onEditorEnter">
        <div class="grid gap-3 sm:grid-cols-2">
          <div>
            <label :for="`${id}-mode`" class="input-label">{{ t('admin.bpsPool.mode') }}</label>
            <select :id="`${id}-mode`" ref="modeControl" v-model="mode" class="input" name="bps-mode" :disabled="!!busy">
              <option v-for="m in modes" :key="m" :value="m">{{ t(`admin.bpsPool.modes.${m}`) }}</option>
            </select>
          </div>
          <div v-if="mode === 'lease'">
            <label :for="`${id}-lease`" class="input-label">{{ t('admin.bpsPool.lease') }}</label>
            <input :id="`${id}-lease`" v-model.number="lease" class="input" name="bps-lease" type="number" min="1" max="86400" step="1" required :disabled="!!busy" :aria-describedby="!validLease ? `${id}-lease-rule` : undefined" />
            <p v-if="!validLease" :id="`${id}-lease-rule`" class="mt-1">{{ t('admin.bpsPool.leaseRule') }}</p>
          </div>
        </div>

        <fieldset class="min-w-0 space-y-2" :disabled="!!busy">
          <legend class="font-medium">{{ t('admin.bpsPool.selected', { count: selected.length }) }}</legend>
          <p v-if="!selected.length">{{ t('admin.bpsPool.emptyDraft') }}</p>
          <ul v-else class="divide-y divide-gray-200 dark:divide-dark-600">
            <li v-for="item in selected" :key="item.id" class="flex items-center justify-between gap-3 py-1">
              <span class="min-w-0 break-all">{{ label(item.id, item.name) }}</span>
              <button type="button" class="btn btn-secondary btn-sm shrink-0" :data-remove="item.id" :aria-label="`${t('admin.bpsPool.remove')} ${label(item.id, item.name)}`" @click="selected = selected.filter(row => row.id !== item.id)">{{ t('admin.bpsPool.remove') }}</button>
            </li>
          </ul>
          <p v-if="mode === 'fixed' && selected.length > 1">{{ t('admin.bpsPool.fixedRule') }}</p>
          <p v-if="selected.length === 64">{{ t('admin.bpsPool.limit') }}</p>
          <label class="input-label" :for="`${id}-search`">{{ t('admin.bpsPool.search') }}</label>
          <div class="flex flex-wrap items-end gap-2">
            <input :id="`${id}-search`" v-model="search" type="search" class="input min-w-0 flex-1" name="bps-search" maxlength="64" @keydown.enter.prevent.stop="searchOptions" />
            <button type="button" class="btn btn-secondary btn-sm" @click="searchOptions">{{ t('admin.bpsPool.searchAction') }}</button>
          </div>
          <label class="input-label" :for="`${id}-option`">{{ t('admin.bpsPool.candidate') }}</label>
          <div class="flex flex-wrap items-center gap-2">
            <select :id="`${id}-option`" v-model="choice" class="input min-w-0 flex-1" name="bps-option" :disabled="!available.length || optionsLoading || optionsError">
              <option :value="null" disabled>{{ t('admin.bpsPool.choose') }}</option>
              <option v-for="item in available" :key="item.id" :value="item.id">{{ label(item.id, item.name) }}</option>
            </select>
            <button type="button" class="btn btn-secondary btn-sm" data-action="add" :disabled="choice === null || selected.length >= 64" @click="add">{{ t('admin.bpsPool.add') }}</button>
          </div>
          <p v-if="optionsLoading" role="status">{{ t('admin.bpsPool.optionsLoading') }}</p>
          <div v-else-if="optionsError" class="flex flex-wrap items-center gap-2">
            <p role="alert">{{ t('admin.bpsPool.optionsError') }}</p>
            <button type="button" class="btn btn-secondary btn-sm" @click="loadOptions(page)">{{ t('admin.bpsPool.retry') }}</button>
          </div>
          <p v-else-if="!available.length">{{ t('admin.bpsPool.noOptions') }}</p>
          <div v-if="pages > 1 && !optionsError" class="flex flex-wrap items-center gap-2">
            <button type="button" class="btn btn-secondary btn-sm" :disabled="page <= 1 || optionsLoading" @click="loadOptions(page - 1)">{{ t('admin.bpsPool.previous') }}</button>
            <span>{{ t('admin.bpsPool.page', { page, pages }) }}</span>
            <button type="button" class="btn btn-secondary btn-sm" data-action="next" :disabled="page >= pages || optionsLoading" @click="loadOptions(page + 1)">{{ t('admin.bpsPool.next') }}</button>
          </div>
        </fieldset>
        <div class="flex flex-wrap gap-2">
          <button type="button" class="btn btn-primary btn-sm" data-action="save" :disabled="!!busy || !validDraft" @click="save">{{ t(busy === 'save' ? 'admin.bpsPool.saving' : 'admin.bpsPool.save') }}</button>
          <button type="button" class="btn btn-secondary btn-sm" data-action="cancel" :disabled="!!busy" @click="cancel">{{ t('admin.bpsPool.cancel') }}</button>
        </div>
      </div>

      <div v-if="view.config" class="space-y-2 border-t border-gray-200 pt-3 dark:border-dark-600">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <h4 class="font-medium">{{ t('admin.bpsPool.runtime') }} · {{ t('admin.bpsPool.process') }}</h4>
          <button type="button" class="btn btn-secondary btn-sm" :disabled="!!busy || confirmDelete" @click="load">{{ t('admin.bpsPool.refresh') }}</button>
        </div>
        <p>{{ t('admin.bpsPool.mode') }}: {{ t(`admin.bpsPool.modes.${view.config.mode}`) }}<template v-if="view.config.mode === 'lease'"> · {{ t('admin.bpsPool.seconds', { n: view.config.lease_seconds }) }}</template></p>
        <ul class="divide-y divide-gray-200 dark:divide-dark-600">
          <li v-for="member in view.members" :key="member.proxy_id" :data-member="member.proxy_id" class="flex flex-wrap items-center justify-between gap-2 py-2">
            <div class="min-w-0 space-y-1">
              <p class="break-all font-medium">{{ label(member.proxy_id, member.name) }}</p>
              <p>{{ te(`admin.bpsPool.status.${member.status}`) ? t(`admin.bpsPool.status.${member.status}`) : t('admin.bpsPool.unknown') }} · {{ t('admin.bpsPool.inflight', { n: member.inflight }) }}</p>
              <div class="flex flex-wrap gap-x-4 gap-y-1 text-xs text-gray-600 dark:text-gray-300">
                <span v-if="member.expires_at">{{ t('admin.bpsPool.expires') }}: <time :datetime="member.expires_at">{{ formatTime(member.expires_at) }}</time></span>
                <span v-else>{{ t('admin.bpsPool.noExpiry') }}</span>
                <span v-if="member.checked_at">{{ t('admin.bpsPool.checked') }}: <time :datetime="member.checked_at">{{ formatTime(member.checked_at) }}</time></span>
                <span v-else>{{ t('admin.bpsPool.neverChecked') }}</span>
              </div>
            </div>
            <button type="button" class="btn btn-secondary btn-sm" :data-probe="member.proxy_id" :aria-label="`${t('admin.bpsPool.probe')} ${label(member.proxy_id, member.name)}`" :disabled="!!busy || confirmDelete || unavailable.includes(member.status)" @click="probe(member.proxy_id)">
              {{ t(busy === 'probe' && probingId === member.proxy_id ? 'admin.bpsPool.probing' : 'admin.bpsPool.probe') }}
            </button>
          </li>
        </ul>
        <p v-if="view.members.some(member => member.status === 'unconfigured')" class="break-words">{{ t('admin.bpsPool.unconfiguredHint') }}</p>
      </div>
    </template>
    <p role="status" class="empty:hidden">{{ notice ? t(`admin.bpsPool.${notice}`) : '' }}</p>
  </section>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, ref, useId, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { bpsPoolAPI, type BPSPoolConfig, type BPSPoolView, type BPSProxyOption } from '@/api/admin/bpsPool'

const props = defineProps<{ accountId: number }>()
const { t, te, locale } = useI18n()
const id = useId()
const modes = ['fixed', 'lease', 'per_request'] as const
const unavailable = ['missing', 'expired', 'inactive', 'probing']
const dateFormat = computed(() => new Intl.DateTimeFormat(locale.value, { dateStyle: 'medium', timeStyle: 'short' }))
const formatTime = (value: string) => {
  const d = new Date(value)
  return Number.isNaN(d.getTime()) ? value : dateFormat.value.format(d)
}
const label = (proxyId: number, name: string) => name ? `${name} (#${proxyId})` : `#${proxyId}`

const view = ref<BPSPoolView | null>(null)
const busy = ref('')
const notice = ref('')
const error = ref('')
const editing = ref(false)
const confirmDelete = ref(false)
const probingId = ref<number | null>(null)
const editButton = ref<HTMLButtonElement>()
const keepButton = ref<HTMLButtonElement>()
const modeControl = ref<HTMLSelectElement>()
let generation = 0

const mode = ref<BPSPoolConfig['mode']>('fixed')
const lease = ref<number | ''>(900)
const selected = ref<BPSProxyOption[]>([])
const validLease = computed(() => typeof lease.value === 'number' && Number.isInteger(lease.value) && lease.value >= 1 && lease.value <= 86400)
const validDraft = computed(() => selected.value.length > 0 && selected.value.length <= 64 &&
  (mode.value !== 'fixed' || selected.value.length === 1) && (mode.value !== 'lease' || validLease.value))

const search = ref('')
let appliedSearch = ''
const page = ref(1)
const pages = ref(0)
const options = ref<BPSProxyOption[]>([])
const optionsLoading = ref(false)
const optionsError = ref(false)
const choice = ref<number | null>(null)
const available = computed(() => options.value.filter(option => !selected.value.some(member => member.id === option.id)))
let optionRequest = 0

async function loadOptions(targetPage: number) {
  const request = ++optionRequest
  choice.value = null
  options.value = []
  page.value = targetPage
  optionsLoading.value = true
  optionsError.value = false
  try {
    const result = await bpsPoolAPI.options(props.accountId, targetPage, appliedSearch)
    if (request !== optionRequest) return
    options.value = result.items
    pages.value = result.pages
  } catch {
    if (request === optionRequest) optionsError.value = true
  } finally {
    if (request === optionRequest) optionsLoading.value = false
  }
}

function searchOptions() {
  appliedSearch = search.value.trim()
  void loadOptions(1)
}

function add() {
  const option = available.value.find(item => item.id === choice.value)
  if (!option || selected.value.length >= 64) return
  selected.value.push(option)
  choice.value = null
}

function startEdit() {
  if (busy.value || !view.value) return
  const { config, members } = view.value
  mode.value = config?.mode ?? 'fixed'
  lease.value = config?.mode === 'lease' ? config.lease_seconds : 900
  selected.value = (config?.proxy_ids ?? []).map(id => ({ id, name: members.find(member => member.proxy_id === id)?.name ?? '' }))
  editing.value = true
  error.value = notice.value = search.value = appliedSearch = ''
  pages.value = 0
  void loadOptions(1)
  void nextTick(() => modeControl.value?.focus())
}

function closeEditor() {
  optionRequest++
  editing.value = confirmDelete.value = false
  void nextTick(() => editButton.value?.focus())
}

function cancel() {
  if (busy.value) return
  closeEditor()
  error.value = notice.value = ''
}

function requestDelete() {
  error.value = notice.value = ''
  confirmDelete.value = true
  void nextTick(() => keepButton.value?.focus())
}

// This panel also lives inside the account editor's form. Numeric entry must not submit it.
function onEditorEnter(event: KeyboardEvent) {
  if (event.target instanceof HTMLButtonElement) event.target.click()
}

const resultMessages = { load: 'refreshed', save: 'saved', delete: 'deleted', probe: 'probeDone' } as const
async function update(action: keyof typeof resultMessages, fetchView: () => Promise<BPSPoolView>) {
  if (busy.value) return
  const current = generation
  const wasLoaded = !!view.value
  busy.value = action
  error.value = notice.value = ''
  try {
    const result = await fetchView()
    if (current !== generation) return
    view.value = result
    if (action === 'save' || action === 'delete') closeEditor()
    if (wasLoaded) notice.value = resultMessages[action]
  } catch {
    if (current === generation) error.value = `${action}Error`
  } finally {
    if (current === generation) busy.value = ''
  }
}

function load() {
  return update('load', () => bpsPoolAPI.get(props.accountId))
}
function save() {
  if (!validDraft.value) return
  return update('save', () => bpsPoolAPI.save(props.accountId, {
    mode: mode.value, proxy_ids: selected.value.map(item => item.id), lease_seconds: mode.value === 'lease' ? Number(lease.value) : 0,
  }))
}
function removePool() {
  if (!confirmDelete.value) return
  return update('delete', async () => {
    await bpsPoolAPI.remove(props.accountId)
    return { config: null, members: [] }
  })
}
function probe(proxyId: number) {
  probingId.value = proxyId
  return update('probe', () => bpsPoolAPI.probe(props.accountId, proxyId))
}

watch(() => props.accountId, () => {
  generation++
  optionRequest++
  view.value = null
  editing.value = confirmDelete.value = false
  busy.value = ''
  void load()
}, { immediate: true })
onBeforeUnmount(() => { generation++; optionRequest++ })
</script>
