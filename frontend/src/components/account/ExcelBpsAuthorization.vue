<template>
  <section class="space-y-3 border-t border-gray-200 pt-4 text-sm dark:border-dark-600">
    <h3 class="font-medium">{{ text('authorization') }}</h3>
    <p role="status">{{ busy ? text('working') : message }}</p>
    <template v-if="status">
      <dl class="grid grid-cols-[auto_minmax(0,1fr)] gap-x-3 gap-y-1">
        <dt>{{ text('credential') }}</dt><dd>{{ safeLabel('states', status.state) }}</dd>
        <dt>{{ text('routing') }}</dt><dd>{{ text(status.ready ? 'ready' : 'notReady') }}</dd>
        <dt>{{ text('reason') }}</dt><dd>{{ safeLabel('reasons', status.reason) }}</dd>
      </dl>
      <p v-if="status.preparation?.plan_id">{{ t('admin.accounts.excelBps.ruleConsent', { plan: status.preparation.plan_id }) }}</p>
      <p v-if="status.preparation?.awaiting_callback">{{ text('callbackPending') }}</p>
      <details>
        <summary class="cursor-pointer py-2">{{ text('history') }}</summary>
        <ul v-if="status.history?.length" class="space-y-1">
          <li v-for="(entry, index) in status.history" :key="index" class="flex flex-wrap justify-between gap-x-3">
            <span>{{ safeLabel('events', entry.event) }}</span><time>{{ formatTime(entry.at) }}</time>
          </li>
        </ul>
        <p v-else>{{ text('noHistory') }}</p>
      </details>
    </template>
    <div class="flex flex-wrap gap-2">
      <button type="button" class="btn btn-secondary" :disabled="busy" @click="run('refresh')">{{ text('refresh') }}</button>
      <button v-if="status" type="button" class="btn btn-secondary" :disabled="busy || !(status.probe_allowed ?? status.ready)" @click="run('probe')">{{ text('probe') }}</button>
      <button v-if="status && !['missing', 'revoked'].includes(status.state)" type="button" class="btn btn-secondary" :disabled="busy" @click="run('revoke')">{{ text('revoke') }}</button>
    </div>
    <fieldset v-if="status && (status.authorize_allowed ?? status.configured)" :disabled="busy" class="min-w-0 space-y-2">
      <legend class="sr-only">{{ text('authorization') }}</legend>
      <label class="flex min-h-11 cursor-pointer items-center gap-2">
        <input v-model="consent" type="checkbox" @change="clearCallback" />{{ text('consent') }}
      </label>
      <button type="button" class="btn btn-secondary" :disabled="!consent" @click="run('authorize')">{{ text('authorize') }}</button>
      <template v-if="authUrl && consent">
        <a class="block py-2 text-primary-700 underline dark:text-primary-300" :href="authUrl" target="_blank" rel="noopener noreferrer" referrerpolicy="no-referrer">{{ text('openConsent') }}</a>
        <label class="block">{{ text('redirect') }}
          <input v-model="redirect" class="input mt-1" type="password" autocomplete="off" spellcheck="false" autocapitalize="none" @keydown.enter.prevent="run('complete')" />
        </label>
        <button type="button" class="btn btn-secondary" :disabled="!redirect.trim()" @click="run('complete')">{{ text('complete') }}</button>
      </template>
    </fieldset>
  </section>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { excelBpsAPI, readExcelBpsCallback, type ExcelBpsStatus } from '@/api/admin/excelBps'

const props = defineProps<{ accountId: number }>()
const { t, locale } = useI18n()
const text = (key: string) => t(`admin.accounts.excelBps.${key}`)
const safeValues = {
  states: ['missing', 'ready', 'forbidden', 'rejected', 'revoked'],
  reasons: ['global_disabled', 'account_disabled', 'ineligible', 'identity_missing', 'identity_mismatch', 'provider_unconfigured', 'authorization_required', 'reauthorize', 'permission_denied', 'no_models', 'ready', 'refresh_due'],
  events: ['authorized', 'refreshed', 'revoked', 'rejected', 'disabled_403', 'moved_403', 'probe_claimed', 'recovered', 'preparing'],
}
const safeLabel = (kind: keyof typeof safeValues, value: string) => safeValues[kind].includes(value) ? text(`${kind}.${value}`) : text('unknown')
function formatTime(value: string) {
  const date = new Date(value)
  return Number.isFinite(date.getTime()) ? date.toLocaleString(locale.value) : text('unknown')
}
const status = ref<ExcelBpsStatus | null>(null)
const busy = ref(false)
const consent = ref(false)
const authUrl = ref('')
const redirect = ref('')
const message = ref('')
function clearCallback() { authUrl.value = ''; redirect.value = '' }
async function run(action: 'refresh' | 'probe' | 'revoke' | 'authorize' | 'complete') {
  if (busy.value) return
  busy.value = true
  message.value = ''
  const id = props.accountId
  try {
    if (action === 'authorize') {
      if (!consent.value) return
      clearCallback()
      const url = new URL((await excelBpsAPI.authorize(id)).url)
      if (url.origin !== 'https://auth.openai.com' || url.username || url.password) throw new Error()
      authUrl.value = url.href
    } else if (action === 'complete') {
      if (!consent.value || !authUrl.value) return
      const callback = readExcelBpsCallback(redirect.value)
      redirect.value = ''
      if (!callback) { message.value = text('invalidCallback'); return }
      await excelBpsAPI.complete(id, callback)
      clearCallback()
      consent.value = false
    } else if (action !== 'refresh') {
      await excelBpsAPI[action](id)
      if (action === 'revoke') { clearCallback(); consent.value = false }
    }
    status.value = await excelBpsAPI.status(id)
  } catch {
    message.value = text('actionError')
    if (action === 'refresh') status.value = null
  } finally { busy.value = false }
}
onMounted(() => run('refresh'))
</script>
