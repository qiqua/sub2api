<template>
  <AppLayout>
    <div class="app-page-scroll mx-auto max-w-[1050px] space-y-5">
      <header class="flex flex-col gap-3 sm:flex-row sm:items-end sm:justify-between">
        <div>
          <h1 class="page-title text-2xl font-semibold text-gray-950 dark:text-white">使用量统计</h1>
          <p class="mt-1 text-sm text-gray-500 dark:text-dark-400">查看当前账户真实 Token 使用量和成本统计</p>
        </div>
        <button type="button" class="btn btn-secondary" :disabled="loading || !!dateError" @click="loadData">
          <Icon name="refresh" size="sm" :class="loading ? 'motion-safe:animate-spin' : ''" />
          <span>刷新</span>
        </button>
      </header>

      <section class="card p-4 sm:p-5">
        <div class="flex flex-wrap items-center justify-between gap-3">
          <div class="flex items-center gap-2 text-sm font-semibold text-gray-900 dark:text-white">
            <Icon name="filter" size="sm" class="text-primary-600" />
            筛选器
            <span class="rounded-full bg-primary-50 px-2 py-0.5 text-xs font-medium text-primary-700 dark:bg-primary-900/30 dark:text-primary-300">已选{{ activeFilterCount }}</span>
          </div>
          <button type="button" class="text-xs font-medium text-gray-500 hover:text-primary-600" @click="resetFilters">清除筛选</button>
        </div>
        <div class="mt-4 grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
          <label class="space-y-1.5">
            <span class="text-xs font-medium text-gray-500 dark:text-dark-400">Key</span>
            <select v-model="filters.apiKeyId" :disabled="!apiKeys" class="input w-full py-2 text-sm">
              <option :value="null">所有 Key</option>
              <option v-for="key in apiKeys" :key="key.id" :value="key.id">{{ key.name }}</option>
            </select>
          </label>
          <label class="space-y-1.5">
            <span class="text-xs font-medium text-gray-500 dark:text-dark-400">模型</span>
            <select v-model="filters.model" class="input w-full py-2 text-sm">
              <option value="">所有模型</option>
              <option v-for="model in modelOptions" :key="model" :value="model">{{ model }}</option>
            </select>
          </label>
          <label class="space-y-1.5">
            <span class="text-xs font-medium text-gray-500 dark:text-dark-400">分组</span>
            <select v-model="filters.groupId" :disabled="!groups" class="input w-full py-2 text-sm">
              <option :value="null">所有分组</option>
              <option v-for="group in groups" :key="group.id" :value="group.id">{{ group.name }}</option>
            </select>
          </label>
          <label class="space-y-1.5">
            <span class="text-xs font-medium text-gray-500 dark:text-dark-400">计费来源</span>
            <select v-model="filters.billingType" class="input w-full py-2 text-sm">
              <option :value="null">全部计费来源</option>
              <option :value="0">余额</option>
              <option :value="1">订阅</option>
            </select>
          </label>
          <label class="space-y-1.5">
            <span class="text-xs font-medium text-gray-500 dark:text-dark-400">压缩请求</span>
            <select v-model="filters.compression" class="input w-full py-2 text-sm">
              <option :value="null">全部请求</option>
              <option :value="true">压缩</option>
              <option :value="false">未压缩</option>
            </select>
          </label>
          <label class="space-y-1.5">
            <span class="text-xs font-medium text-gray-500 dark:text-dark-400">从</span>
            <input v-model="startDate" type="date" required class="input w-full py-2 text-sm" :max="endDate" :aria-invalid="!!dateError" />
          </label>
          <label class="space-y-1.5">
            <span class="text-xs font-medium text-gray-500 dark:text-dark-400">到</span>
            <input v-model="endDate" type="date" required class="input w-full py-2 text-sm" :min="startDate" :aria-invalid="!!dateError" />
          </label>
        </div>
        <div class="mt-4 flex flex-wrap items-center gap-2 border-t border-gray-100 pt-4 dark:border-dark-700">
          <span class="mr-1 text-xs text-gray-500 dark:text-dark-400">快捷时间</span>
          <button v-for="range in ranges" :key="range.label" type="button" class="btn btn-secondary btn-sm" :aria-pressed="selectedRange === range" :class="selectedRange === range ? 'ring-2 ring-primary-500/30' : ''" @click="selectRange(range)">{{ range.label }}</button>
        </div>
        <p v-if="dateError" role="alert" class="mt-3 text-sm text-red-700 dark:text-red-300">{{ dateError }}</p>
        <div v-if="keyError || groupError" role="alert" class="mt-3 flex flex-wrap items-center gap-2 text-sm text-red-700 dark:text-red-300">
          <span v-if="keyError">Key 加载失败：{{ keyError }}</span>
          <span v-if="groupError">分组加载失败：{{ groupError }}</span>
          <button type="button" class="btn btn-secondary btn-sm" :disabled="optionsLoading" @click="loadFilterOptions">重试筛选项</button>
        </div>
      </section>

      <div v-if="errorMessage" class="rounded-xl border border-red-200 bg-red-50 px-4 py-3 text-sm text-red-700 dark:border-red-900/50 dark:bg-red-950/30 dark:text-red-300" role="alert">用量加载失败：{{ errorMessage }}</div>
      <section v-if="snapshot" class="grid gap-3 sm:grid-cols-2 xl:grid-cols-4">
        <article v-for="stat in stats" :key="stat.label" class="card p-4">
          <p class="text-xs font-medium text-gray-500 dark:text-dark-400">{{ stat.label }}</p>
          <p class="mt-3 text-2xl font-semibold tracking-tight" :class="stat.tone === 'success' ? 'text-emerald-600 dark:text-emerald-400' : 'text-gray-950 dark:text-white'">{{ stat.value }}</p>
          <p v-if="stat.detail" class="mt-2 text-xs text-gray-400 dark:text-dark-500">{{ stat.detail }}</p>
        </article>
      </section>

      <section class="card overflow-hidden">
        <div class="flex flex-col gap-2 border-b border-gray-100 px-5 py-4 sm:flex-row sm:items-center sm:justify-between dark:border-dark-700">
          <div>
            <h2 class="text-base font-semibold text-gray-900 dark:text-white">使用量明细</h2>
            <p class="mt-1 text-xs text-gray-500 dark:text-dark-400">数据来自当前账户的 usage_logs 聚合结果</p>
          </div>
          <div class="flex items-center gap-2">
            <select v-model="groupBy" aria-label="明细分组" class="input py-2 text-sm"><option value="date">按日期</option><option value="model">按模型</option></select>
            <label v-if="groupBy === 'date'" class="flex items-center gap-2 text-xs text-gray-500 dark:text-dark-400"><input v-model="hourly" type="checkbox" class="h-4 w-4 rounded border-gray-300 text-primary-600" /> 小时粒度</label>
          </div>
        </div>
        <div v-if="loading" class="px-5 py-12 text-center text-sm text-gray-500 dark:text-dark-400" role="status">正在加载用量数据…</div>
        <div v-else-if="snapshot && !rows.length" class="px-5 py-12 text-center text-sm text-gray-500 dark:text-dark-400">当前筛选范围暂无用量数据</div>
        <div v-else-if="snapshot" class="overflow-x-auto">
          <table class="min-w-[760px] w-full text-left text-sm">
            <thead class="bg-gray-50/80 text-xs text-gray-500 dark:bg-dark-900/40 dark:text-dark-400"><tr><th v-for="head in headers" :key="head" class="px-5 py-3 font-medium">{{ head }}</th></tr></thead>
            <tbody class="divide-y divide-gray-100 dark:divide-dark-700">
              <tr v-for="row in rows" :key="rowLabel(row)" class="text-gray-700 dark:text-dark-200">
                <td class="px-5 py-3 font-medium">{{ rowLabel(row) }}</td>
                <td class="px-5 py-3">{{ row.requests.toLocaleString() }}</td>
                <td class="px-5 py-3">{{ formatCompactNumber(row.input_tokens) }}</td>
                <td class="px-5 py-3">{{ formatCompactNumber(row.output_tokens) }}</td>
                <td class="px-5 py-3">{{ formatCompactNumber(row.cache_read_tokens) }}</td>
                <td class="px-5 py-3">{{ formatCompactNumber(row.cache_creation_tokens) }}</td>
                <td class="px-5 py-3">{{ formatCompactNumber(row.total_tokens) }}</td>
                <td class="px-5 py-3 text-emerald-600">{{ cacheRate(row) }}</td>
                <td class="px-5 py-3 font-medium">${{ row.actual_cost.toFixed(6) }}</td>
              </tr>
            </tbody>
          </table>
        </div>
        <div v-if="snapshot" class="flex items-center justify-between border-t border-gray-100 px-5 py-3 text-xs text-gray-500 dark:border-dark-700 dark:text-dark-400"><span>共 {{ rows.length }} 条</span><span>{{ startDate }} 至 {{ endDate }}</span></div>
      </section>
      <p v-if="snapshot" class="text-right text-xs text-gray-400">最近刷新 {{ formatTime(snapshot.generated_at) }}</p>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onMounted, reactive, ref, shallowRef, watch } from 'vue'
import AppLayout from '@/components/layout/AppLayout.vue'
import Icon from '@/components/icons/Icon.vue'
import { keysAPI, usageAPI, userGroupsAPI } from '@/api'
import type { UsageDashboardSnapshotV2Response } from '@/api/usage'
import type { ApiKey, Group, ModelStat, TrendDataPoint } from '@/types'
import { extractApiErrorMessage } from '@/utils/apiError'
import { formatCompactNumber, formatDateLocalInput, formatTime } from '@/utils/format'

type Snapshot = UsageDashboardSnapshotV2Response & { trend: TrendDataPoint[]; models: ModelStat[] }
type QuickRange = { label: string; days: number }

const loading = ref(false)
const errorMessage = ref('')
const snapshot = shallowRef<Snapshot | null>(null)
const apiKeys = shallowRef<ApiKey[] | null>(null)
const groups = shallowRef<Group[] | null>(null)
const keyError = ref('')
const groupError = ref('')
const optionsLoading = ref(false)
const groupBy = ref<'date' | 'model'>('date')
const hourly = ref(false)
const ranges: QuickRange[] = [{ label: '今天', days: 1 }, { label: '近 7 天', days: 7 }, { label: '近 30 天', days: 30 }]

function rangeStart(end: Date, days: number) {
  return formatDateLocalInput(new Date(end.getFullYear(), end.getMonth(), end.getDate() - days + 1))
}

const today = new Date()
const startDate = ref(rangeStart(today, 30))
const endDate = ref(formatDateLocalInput(today))
const dateError = computed(() => {
  if (![startDate.value, endDate.value].every(date => /^\d{4}-\d{2}-\d{2}$/.test(date))) return '请选择完整的起止日期'
  return startDate.value > endDate.value ? '开始日期不能晚于结束日期' : ''
})
const selectedRange = computed(() => {
  const now = new Date()
  return endDate.value === formatDateLocalInput(now) ? ranges.find(range => rangeStart(now, range.days) === startDate.value) : undefined
})
const filters = reactive<{ apiKeyId: number | null; model: string; groupId: number | null; billingType: number | null; compression: boolean | null }>({ apiKeyId: null, model: '', groupId: null, billingType: null, compression: null })
const activeFilterCount = computed(() => [filters.apiKeyId, filters.model, filters.groupId, filters.billingType, filters.compression].filter((value) => value !== null && value !== '').length)

const optionScope = computed(() => ({
  start_date: startDate.value,
  end_date: endDate.value,
  api_key_id: filters.apiKeyId ?? undefined,
  group_id: filters.groupId ?? undefined,
  billing_type: filters.billingType,
  native_compaction_v2: filters.compression,
}))
const knownModels = shallowRef<{ scope: typeof optionScope.value; names: string[] }>()
const modelOptions = computed(() => {
  const names = knownModels.value?.scope === optionScope.value ? knownModels.value.names : []
  return filters.model && !names.includes(filters.model) ? [filters.model, ...names] : names
})
const requestParams = computed(() => ({
  ...optionScope.value,
  model: filters.model || undefined,
  granularity: hourly.value ? 'hour' as const : 'day' as const,
  include_trend: true,
  include_model_stats: true,
  include_group_stats: false,
}))

const stats = computed(() => {
  if (!snapshot.value) return []
  let requests = 0, input = 0, output = 0, cacheRead = 0, cacheWrite = 0, tokens = 0, cost = 0
  for (const point of snapshot.value.trend) {
    requests += point.requests
    input += point.input_tokens
    output += point.output_tokens
    cacheRead += point.cache_read_tokens
    cacheWrite += point.cache_creation_tokens
    tokens += point.total_tokens
    cost += point.actual_cost
  }
  const amount = `$${cost.toFixed(6)}`
  const source = filters.billingType === 0 ? '余额' : filters.billingType === 1 ? '订阅' : null
  return [
    { label: '总请求数', value: requests.toLocaleString() },
    { label: '输入 Tokens', value: formatCompactNumber(input) },
    { label: '输出 Tokens', value: formatCompactNumber(output) },
    { label: '缓存读取', value: formatCompactNumber(cacheRead) },
    { label: '缓存写入', value: formatCompactNumber(cacheWrite) },
    { label: '总 Token', value: formatCompactNumber(tokens) },
    { label: '实际成本', value: amount, tone: 'success', detail: source ? `${source}消耗 ${amount}` : undefined },
  ]
})

const headers = computed(() => [groupBy.value === 'model' ? '模型' : snapshot.value?.granularity === 'hour' ? '小时' : '日期', '请求数', '输入', '输出', '缓存读', '缓存写', '总 Token', '缓存率', '实际成本'])
const rows = computed(() => (groupBy.value === 'model' ? snapshot.value?.models : snapshot.value?.trend) ?? [])

function rowLabel(row: TrendDataPoint | ModelStat) {
  return 'model' in row ? row.model : row.date
}

function cacheRate(row: TrendDataPoint | ModelStat) {
  const prompt = row.input_tokens + row.cache_creation_tokens + row.cache_read_tokens
  return prompt > 0 ? `${(row.cache_read_tokens * 100 / prompt).toFixed(1)}%` : '不适用'
}

async function loadFilterOptions() {
  optionsLoading.value = true
  await Promise.all([
    apiKeys.value === null && loadAllKeys().then(keys => {
      apiKeys.value = keys
      keyError.value = ''
    }).catch(error => { keyError.value = extractApiErrorMessage(error, '无法获取 Key') }),
    groups.value === null && userGroupsAPI.getAvailable().then(result => {
      groups.value = result
      groupError.value = ''
    }).catch(error => { groupError.value = extractApiErrorMessage(error, '无法获取分组') }),
  ])
  optionsLoading.value = false
}

async function loadAllKeys(): Promise<ApiKey[]> {
  const first = await keysAPI.list(1, 100)
  const result = [...first.items]
  for (let page = 2; page <= first.pages; page += 1) {
    const next = await keysAPI.list(page, 100)
    result.push(...next.items)
  }
  return result
}

let requestSequence = 0
async function loadData() {
  const sequence = ++requestSequence
  snapshot.value = null
  loading.value = !dateError.value
  errorMessage.value = ''
  if (dateError.value) return
  try {
    const params = requestParams.value
    const response = await usageAPI.getDashboardSnapshotV2(params)
    if (sequence !== requestSequence) return
    if (!Array.isArray(response.trend) || !Array.isArray(response.models)) throw new Error('用量明细不完整，请刷新重试')
    snapshot.value = { ...response, trend: response.trend, models: response.models }
    if (!params.model) knownModels.value = { scope: optionScope.value, names: response.models.map(item => item.model).filter(Boolean).sort() }
  } catch (error) {
    if (sequence !== requestSequence) return
    errorMessage.value = extractApiErrorMessage(error, '用量数据加载失败')
  } finally {
    if (sequence === requestSequence) loading.value = false
  }
}
function selectRange(range: QuickRange) {
  const now = new Date()
  startDate.value = rangeStart(now, range.days)
  endDate.value = formatDateLocalInput(now)
}

function resetFilters() {
  filters.apiKeyId = null
  filters.model = ''
  filters.groupId = null
  filters.billingType = null
  filters.compression = null
  selectRange(ranges[2])
}

watch(requestParams, loadData, { immediate: true })
onMounted(loadFilterOptions)
</script>
