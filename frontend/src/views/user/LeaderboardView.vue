<!--
 * [INPUT]: 依赖 getLeaderboard 用量排行接口与 AppStore 公开站点配置（用户排行隐藏开关与订阅开关）
 * [OUTPUT]: 对外提供用户端用量排行榜路由视图 LeaderboardView
 * [POS]: 位于 views/user 的多维统计视图，按站点隐私与计费模式动态收敛余额用户、订阅用户、模型与密钥排行维度
 * [PROTOCOL]: Update this header on change, then check GEMINI.md
-->
<template>
  <AppLayout>
    <div class="app-page-scroll mx-auto max-w-[1050px] space-y-5">
      <header class="flex flex-col gap-3 sm:flex-row sm:items-end sm:justify-between">
        <div>
          <h1 class="page-title text-2xl font-semibold text-gray-950 dark:text-white">{{ t('leaderboard.title') }}</h1>
          <p class="mt-1 text-sm text-gray-500 dark:text-dark-400">{{ t('leaderboard.description') }}</p>
        </div>
        <div class="flex items-center gap-2">
          <label class="flex items-center gap-2 whitespace-nowrap text-sm">
            {{ t('leaderboard.period') }}
            <select v-model="period" class="input py-2 text-sm">
              <option v-for="p in periods" :key="p" :value="p">{{ t(`leaderboard.${p}`) }}</option>
            </select>
          </label>
          <button class="btn btn-secondary" type="button" :disabled="loading" @click="refresh++">
            <Icon name="refresh" size="sm" />{{ t('common.refresh') }}
          </button>
        </div>
      </header>
      <div class="flex gap-5 overflow-x-auto border-b border-gray-200 dark:border-dark-700" role="group" :aria-label="t('leaderboard.dimension')">
        <button v-for="tab in dimensions" :key="tab" type="button" :aria-pressed="dimension === tab"
          class="min-h-11 shrink-0 border-b-2 px-1 text-sm font-medium"
          :class="dimension === tab ? 'border-primary-600 text-primary-600 dark:text-primary-300' : 'border-transparent text-gray-600 dark:text-dark-300'"
          @click="dimension = tab">{{ t(`leaderboard.tabs.${tab}`) }}</button>
      </div>
      <section class="card overflow-hidden" :aria-busy="loading">
        <div class="border-b border-gray-100 px-5 py-4 dark:border-dark-700">
          <h2 class="text-lg font-semibold">{{ t(`leaderboard.tabs.${dimension}`) }}</h2>
          <p v-if="response" class="mt-1 text-sm text-gray-600 dark:text-dark-300">{{ t('leaderboard.coverage', {
            start: response.start_date, end: response.end_date, count: response.items.length, total: response.total_items
          }) }}</p>
        </div>
        <p v-if="loading" role="status" class="p-5">{{ t('leaderboard.loading') }}</p>
        <p v-else-if="errorMessage" role="alert" class="p-5 text-red-700 dark:text-red-300">{{ errorMessage }}</p>
        <template v-else-if="response">
          <dl class="grid gap-3 border-b border-gray-100 p-5 sm:grid-cols-2 lg:grid-cols-4 dark:border-dark-700">
            <div v-for="stat in summary" :key="stat.label">
              <dt class="text-xs text-gray-600 dark:text-dark-300">{{ stat.label }}</dt>
              <dd class="mt-2 text-xl font-semibold tabular-nums">{{ stat.value }}</dd>
            </div>
          </dl>
          <p v-if="!response.items.length" class="px-5 py-8 text-center text-sm" role="status">{{ t('leaderboard.empty') }}</p>
          <div v-else class="overflow-x-auto">
            <table class="w-full min-w-[520px] text-left text-sm">
              <thead class="bg-gray-50 text-gray-600 dark:bg-dark-900 dark:text-dark-300">
                <tr>
                  <th scope="col" class="px-5 py-3">{{ t('leaderboard.rank') }}</th>
                  <th scope="col" class="px-5 py-3">{{ t(userRanking ? 'leaderboard.user' : dimension === 'models' ? 'leaderboard.model' : 'leaderboard.key') }}</th>
                  <th scope="col" class="px-5 py-3 text-right">{{ t('leaderboard.requests') }}</th>
                  <th scope="col" class="px-5 py-3 text-right">{{ t('leaderboard.tokens') }}</th>
                  <th scope="col" class="px-5 py-3 text-right">{{ t('leaderboard.spend') }}</th>
                </tr>
              </thead>
              <tbody class="divide-y divide-gray-100 dark:divide-dark-700">
                <tr v-for="(row, index) in response.items" :key="index" class="tabular-nums">
                  <td class="px-5 py-3">{{ index + 1 }}</td>
                  <th scope="row" class="px-5 py-3 font-medium">{{ userRanking ? t(index + 1 === response.my_rank ? 'leaderboard.self' : 'leaderboard.anonymous') : row.name }}</th>
                  <td class="px-5 py-3 text-right">{{ row.requests.toLocaleString() }}</td>
                  <td class="px-5 py-3 text-right">{{ row.tokens.toLocaleString() }}</td>
                  <td class="px-5 py-3 text-right font-semibold text-emerald-700 dark:text-emerald-400">${{ row.actual_cost.toFixed(6) }}</td>
                </tr>
              </tbody>
            </table>
          </div>
        </template>
      </section>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, getCurrentInstance, ref, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import AppLayout from '@/components/layout/AppLayout.vue'
import Icon from '@/components/icons/Icon.vue'
import { getLeaderboard, type UsageLeaderboardDimension, type UsageLeaderboardResponse } from '@/api/usage'
import { useAppStore } from '@/stores/app'
import { extractApiErrorMessage } from '@/utils/apiError'

const { t } = useI18n()
const hasPiniaPlugin = Boolean(getCurrentInstance()?.appContext.config.globalProperties.$pinia)
const periods = ['today', 'week', 'month'] as const
const period = ref<(typeof periods)[number]>('today')
const publicSettings = computed(() => (hasPiniaPlugin ? useAppStore().cachedPublicSettings : undefined))
const hideUserRanking = computed(() => publicSettings.value?.channel_monitor_hide_user_ranking === true)
const subscriptionEnabled = computed(() => publicSettings.value?.subscription_enabled !== false)
const dimensions = computed<UsageLeaderboardDimension[]>(() => {
  const items: UsageLeaderboardDimension[] = []
  if (!hideUserRanking.value) {
    items.push('balance_users')
    if (subscriptionEnabled.value) items.push('subscription_users')
  }
  items.push('models', 'api_keys')
  return items
})
const dimension = ref<UsageLeaderboardDimension>(hideUserRanking.value ? 'models' : 'balance_users')
watch(dimensions, (allowed) => {
  if (!allowed.includes(dimension.value) && allowed.length > 0) {
    dimension.value = allowed[0]
  }
})
const refresh = ref(0)
const response = ref<UsageLeaderboardResponse | null>(null)
const loading = ref(false)
const errorMessage = ref('')

const userRanking = computed(() => dimension.value === 'balance_users' || dimension.value === 'subscription_users')
const summary = computed(() => {
  const data = response.value
  if (!data) return []
  const stats = [
    { label: t('leaderboard.totalSpend'), value: `$${data.total_actual_cost.toFixed(6)}` },
    { label: t('leaderboard.totalRequests'), value: data.total_requests.toLocaleString() },
    { label: t('leaderboard.totalTokens'), value: data.total_tokens.toLocaleString() },
  ]
  if (userRanking.value) stats.push({ label: t('leaderboard.myRank'), value: data.my_rank?.toString() ?? t('leaderboard.unranked') })
  return stats
})

watch([period, dimension, refresh], async ([selectedPeriod, selectedDimension], _, onCleanup) => {
  const controller = new AbortController()
  onCleanup(() => controller.abort())
  loading.value = true
  response.value = null
  errorMessage.value = ''
  try {
    const data = await getLeaderboard({ period: selectedPeriod, dimension: selectedDimension, limit: 10 }, controller.signal)
    if (!Array.isArray(data?.items)) throw new Error(t('leaderboard.loadError'))
    if (!controller.signal.aborted) response.value = data
  } catch (err) {
    if (!controller.signal.aborted) errorMessage.value = extractApiErrorMessage(err, t('leaderboard.loadError'))
  } finally {
    if (!controller.signal.aborted) loading.value = false
  }
}, { immediate: true })
</script>
