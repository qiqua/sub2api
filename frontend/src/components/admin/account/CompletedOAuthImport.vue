<template>
  <div v-if="result" role="status" class="space-y-2 rounded-lg border p-4 dark:border-dark-700">
    <p class="font-medium">{{ t(result.created ? 'admin.oauthImport.created' : 'admin.oauthImport.reused', { id: result.account_id }) }}</p>
    <p>{{ t(result.schedulable ? 'admin.oauthImport.ready' : 'admin.oauthImport.paused') }} <span v-if="result.pause_reason">{{ pauseReason(result.pause_reason) }}</span></p>
  </div>
  <form v-else class="space-y-4" @submit.prevent="session ? complete() : generate()">
    <p class="text-sm text-gray-600 dark:text-dark-300">{{ t('admin.oauthImport.oauthHint') }}</p>
    <label class="block">
      <span class="input-label">{{ t('admin.oauthImport.name') }}</span>
      <input v-model.trim="name" class="input" maxlength="100" required :disabled="busy" />
    </label>
    <label class="block">
      <span class="input-label">{{ t('admin.oauthImport.proxy') }}</span>
      <input v-model="proxy" class="input" type="number" min="1" step="1" :max="Number.MAX_SAFE_INTEGER" :disabled="busy || !!session" />
    </label>
    <template v-if="session">
      <a :href="session.url" target="_blank" rel="noopener noreferrer" class="btn btn-secondary">{{ t('admin.oauthImport.open') }}</a>
      <div>
        <label :for="callbackId" class="input-label">{{ t('admin.oauthImport.callback') }}</label>
        <input :id="callbackId" ref="callbackInput" v-model.trim="callback" type="url" required class="input" autocomplete="off" autocapitalize="none" spellcheck="false" :disabled="busy" :aria-describedby="`${callbackId}-hint`" />
        <p :id="`${callbackId}-hint`" class="mt-1 text-sm text-gray-600 dark:text-dark-300">{{ t('admin.oauthImport.callbackHint') }}</p>
      </div>
    </template>
    <p v-if="error" role="alert" class="text-sm text-red-700 dark:text-red-400">{{ error }}</p>
    <div class="flex flex-wrap gap-2">
      <button type="submit" class="btn btn-primary" :disabled="busy || !name.trim()">
        {{ session ? t(busy ? 'admin.oauthImport.completing' : 'admin.oauthImport.finish') : t(busy ? 'admin.oauthImport.generating' : 'admin.oauthImport.generate') }}
      </button>
      <button v-if="session" type="button" class="btn btn-secondary" :disabled="busy" @click="restart">{{ t('admin.oauthImport.restart') }}</button>
    </div>
  </form>
</template>

<script setup lang="ts">
import { ref, shallowRef, useId } from 'vue'
import { adminAPI } from '@/api/admin'
import { completeOpenAIImport, type CompletedImportResult } from '@/api/admin/oauthImportConfig'
import { useOAuthImportMessages } from '@/composables/useOAuthImportMessages'
import { useAuthStore } from '@/stores/auth'
import { extractApiErrorMessage } from '@/utils/apiError'

const emit = defineEmits<{ busy: [value: boolean]; completed: [] }>()
const { t, pauseReason } = useOAuthImportMessages()
const auth = useAuthStore()
const name = ref('')
const proxy = ref<number | ''>('')
const callbackId = useId()
const callback = ref('')
const callbackInput = ref<HTMLInputElement>()
const session = shallowRef<{ id: string; state: string; url: string; redirect: URL; proxyId?: number }>()
const result = shallowRef<CompletedImportResult>()
const busy = ref(false)
const error = ref('')

function setBusy(value: boolean) {
  busy.value = value
  emit('busy', value)
}
function restart() {
  callback.value = ''
  session.value = undefined
  error.value = ''
}
async function generate() {
  if (!auth.isAdmin || busy.value || !name.value.trim()) return
  restart()
  setBusy(true)
  try {
    const proxyId = proxy.value || undefined
    const response = await adminAPI.accounts.generateAuthUrl('/admin/openai/generate-auth-url', proxyId ? { proxy_id: proxyId } : {})
    const url = new URL(response.auth_url)
    const state = url.searchParams.get('state')
    const redirect = url.searchParams.get('redirect_uri')
    if (!state || !redirect || !response.session_id || url.origin !== 'https://auth.openai.com') throw new Error(t('admin.oauthImport.invalidLink'))
    session.value = { id: response.session_id, state, url: url.href, redirect: new URL(redirect), proxyId }
  } catch (err) {
    error.value = err instanceof TypeError ? t('admin.oauthImport.invalidLink') : extractApiErrorMessage(err, t('admin.oauthImport.invalidLink'))
  } finally {
    setBusy(false)
  }
}
async function complete() {
  const active = session.value
  if (!auth.isAdmin || !active || busy.value || !name.value.trim()) return
  let url: URL
  try {
    url = new URL(callback.value)
  } catch {
    error.value = t('admin.oauthImport.invalidCallback')
    callbackInput.value?.focus()
    return
  }
  const params = url.searchParams
  const code = params.get('code')
  const state = params.get('state')
  if (url.origin !== active.redirect.origin || url.pathname !== active.redirect.pathname || params.has('error') || !code || params.getAll('code').length !== 1 || state !== active.state || params.getAll('state').length !== 1) {
    error.value = t('admin.oauthImport.invalidCallback')
    callbackInput.value?.focus()
    return
  }
  error.value = ''
  setBusy(true)
  try {
    result.value = await completeOpenAIImport({ session_id: active.id, state, code, name: name.value.trim(), ...(active.proxyId ? { proxy_id: active.proxyId } : {}) })
    restart()
    emit('completed')
  } catch (err) {
    // The server may already have redeemed the single-use authorization code.
    restart()
    error.value = extractApiErrorMessage(err, t('admin.oauthImport.failed'))
  } finally {
    setBusy(false)
  }
}
</script>
