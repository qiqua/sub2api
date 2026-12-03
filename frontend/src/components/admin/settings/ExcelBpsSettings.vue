<template>
  <section class="card">
    <header class="border-b border-gray-100 px-6 py-4 dark:border-dark-700">
      <h2 class="text-lg font-semibold">{{ text('title') }}</h2>
      <p class="input-hint">{{ text('globalHint') }}</p>
    </header>
    <div class="space-y-3 p-6 text-sm">
      <fieldset v-if="form" :disabled="busy" class="min-w-0">
        <legend class="sr-only">{{ text('title') }}</legend>
        <label v-for="(label, key) in flags" :key="key" class="flex min-h-11 cursor-pointer items-center gap-2">
          <input v-model="form[key]" type="checkbox" :name="key" />{{ text(label) }}
        </label>
        <label class="mt-2 block">{{ text('globalGroup') }}
          <input ref="groupInput" v-model.number="form.recovery_group_id" class="input mt-1" type="number" inputmode="numeric" min="0" step="1" @keydown.enter.prevent="save" />
        </label>
        <button type="button" class="btn btn-secondary mt-4" @click="save">{{ text('saveSettings') }}</button>
      </fieldset>
      <p v-if="busy || message" role="status">{{ busy ? text('working') : message }}</p>
      <button v-if="!form && !busy" type="button" class="btn btn-secondary" @click="load">{{ text('retry') }}</button>
    </div>
  </section>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { excelBpsAPI, type ExcelBpsSettings } from '@/api/admin/excelBps'

const { t } = useI18n()
const text = (key: string) => t(`admin.accounts.excelBps.${key}`)
const flags = { enabled: 'globalEnabled', auto_disable_403: 'autoDisable', auto_move_on_403: 'globalAutoMove', recovery_probe: 'recoveryProbe' } as const
const form = ref<ExcelBpsSettings | null>(null)
const busy = ref(false)
const message = ref('')
const groupInput = ref<HTMLInputElement>()
async function load() {
  busy.value = true
  message.value = ''
  try { form.value = await excelBpsAPI.settings() }
  catch { message.value = text('loadError') }
  finally { busy.value = false }
}
async function save() {
  if (busy.value || !form.value || !groupInput.value?.reportValidity()) return
  const recoveryGroup = Number(form.value.recovery_group_id)
  if (!Number.isSafeInteger(recoveryGroup) || recoveryGroup < 0) { message.value = text('invalidGroup'); return }
  busy.value = true
  message.value = ''
  try {
    form.value = await excelBpsAPI.saveSettings({ ...form.value, recovery_group_id: recoveryGroup })
    message.value = text('saved')
  } catch { message.value = text('saveError') }
  finally { busy.value = false }
}
onMounted(load)
</script>
