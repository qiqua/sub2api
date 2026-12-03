<template>
  <section class="card min-w-0 space-y-4 p-4 sm:p-6" aria-labelledby="oauth429-history">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <h2 id="oauth429-history" class="text-lg font-semibold">{{ t('admin.oauth429.history') }}</h2>
      <button type="button" class="btn btn-secondary min-h-11" :disabled="loading" @click="load(offset)">{{ t('admin.oauth429.refresh') }}</button>
    </div>
    <p v-if="loading" role="status">{{ t('admin.oauth429.loading') }}</p>
    <p v-else-if="failed" role="alert">{{ t('admin.oauth429.historyError') }}</p>
    <p v-else-if="!rows.length" role="status">{{ t('admin.oauth429.empty') }}</p>
    <ol v-else class="divide-y divide-gray-200 dark:divide-dark-700">
      <li v-for="item in rows" :key="item.trigger_id" class="break-words py-3">
        <details>
          <summary class="min-h-11 cursor-pointer py-2">
            <strong>{{ t('admin.oauth429.account', { n: item.account_id }) }} · {{ item.model }}</strong>
            <span class="ml-2">{{ label(item.state) }}</span>
            <time class="block text-sm sm:ml-2 sm:inline" :datetime="item.triggered_at">{{ date(item.triggered_at) }}</time>
          </summary>
          <div class="mt-2 space-y-4 text-sm">
            <div>
              <h3 class="font-semibold">{{ t('admin.oauth429.evidence') }}</h3>
              <p>{{ t('admin.oauth429.episode') }} {{ item.trigger_id }} · {{ t('admin.oauth429.revision', { n: item.revision }) }} · {{ item.endpoint }}</p>
              <p>{{ date(item.window_start) }} – {{ date(item.triggered_at) }}</p>
              <p>{{ t('admin.oauth429.counts', { samples: item.sample_count, errors: item.error_count, limited: item.limited_count }) }}</p>
              <p v-if="item.reason">{{ t('admin.oauth429.reason') }}: {{ label(item.reason) }}</p>
            </div>
            <div>
              <h3 class="font-semibold">{{ t('admin.oauth429.runs') }}</h3>
              <ol v-if="item.runs.length" class="list-inside list-decimal space-y-1">
                <li v-for="(run, index) in item.runs" :key="index">
                  <time :datetime="run.started_at">{{ date(run.started_at) }}</time>
                  <template v-if="run.finished_at"> – {{ date(run.finished_at) }}</template>
                  · <span v-if="run.http_status">HTTP {{ run.http_status }} · </span>{{ label(run.verdict) }}
                </li>
              </ol>
              <p v-else>{{ t('admin.oauth429.noRuns') }}</p>
            </div>
            <div>
              <h3 class="font-semibold">{{ t('admin.oauth429.changes') }}</h3>
              <template v-if="item.actual_actions">
                <p v-if="item.actual_actions.selected_group_ids?.length">{{ t('admin.oauth429.selectedGroups') }}: {{ item.actual_actions.selected_group_ids.join(', ') }}</p>
                <dl v-if="fields(item.actual_actions).length" class="mt-1 space-y-2">
                  <div v-for="key in fields(item.actual_actions)" :key="key" class="grid gap-x-3 sm:grid-cols-3">
                    <dt class="font-medium">{{ t(`admin.oauth429.${key}`) }}</dt>
                    <dd>{{ t('admin.oauth429.before') }}: {{ value(item.actual_actions.before[key]) }}</dd>
                    <dd>{{ t('admin.oauth429.after') }}: {{ value(item.actual_actions.after[key]) }}</dd>
                  </div>
                </dl>
                <p v-else>{{ t('admin.oauth429.noChanges') }}</p>
              </template>
              <p v-else>{{ t('admin.oauth429.noChanges') }}</p>
            </div>
          </div>
        </details>
      </li>
    </ol>
    <div class="flex flex-wrap items-center gap-3">
      <button type="button" class="btn btn-secondary min-h-11" :disabled="loading || offset === 0" @click="load(offset - size)">{{ t('admin.oauth429.previous') }}</button>
      <button type="button" class="btn btn-secondary min-h-11" :disabled="loading || failed || !hasNext" @click="load(offset + size)">{{ t('admin.oauth429.next') }}</button>
      <span v-if="!loading && !failed && rows.length" role="status">{{ t('admin.oauth429.range', { first: offset + 1, last: offset + rows.length }) }}</span>
    </div>
  </section>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import { oauth429API, type OAuth429HistoryItem, type OAuth429ActionValues } from '@/api/admin/oauth429'
import { formatDateTime } from '@/utils/format'

const { t, te, locale } = useI18n()
const size = 20
const offset = ref(0)
const rows = ref<OAuth429HistoryItem[]>([])
const hasNext = ref(false)
const loading = ref(false)
const failed = ref(false)
const actionKeys = ['concurrency', 'model_mapping', 'compact_model_mapping', 'schedulable', 'passthrough', 'passthrough_model_filter', 'group_ids'] as const

function fields(actions: NonNullable<OAuth429HistoryItem['actual_actions']>) {
  return actionKeys.filter(key => key in actions.before || key in actions.after)
}
function value(v: OAuth429ActionValues[keyof OAuth429ActionValues]) {
  if (v === undefined || v === null) return t('admin.oauth429.unavailable')
  if (typeof v === 'boolean') return t(v ? 'admin.oauth429.yes' : 'admin.oauth429.no')
  if (Array.isArray(v)) return v.join(', ') || t('admin.oauth429.none')
  if (typeof v === 'object') return Object.entries(v).map(([from, to]) => `${from} → ${to}`).join(', ') || t('admin.oauth429.none')
  return String(v)
}
function label(code: string) { return te(`admin.oauth429.${code}`) ? t(`admin.oauth429.${code}`) : code }
function date(iso: string) { return formatDateTime(iso, undefined, locale.value) }

async function load(nextOffset: number) {
  if (loading.value) return
  loading.value = true
  failed.value = false
  offset.value = nextOffset
  try {
    const batch = await oauth429API.history(size + 1, nextOffset)
    rows.value = batch.slice(0, size)
    hasNext.value = batch.length > size
  } catch {
    failed.value = true
  } finally {
    loading.value = false
  }
}
onMounted(() => load(0))
</script>
