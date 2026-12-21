<template>
  <div class="min-h-screen bg-gray-50 text-gray-900 dark:bg-dark-950 dark:text-white">
    <header class="border-b border-gray-200 bg-white/95 dark:border-dark-800 dark:bg-dark-900/95">
      <div class="mx-auto flex max-w-7xl flex-col gap-4 px-4 py-5 sm:px-6 lg:flex-row lg:items-center lg:justify-between lg:px-8">
        <div>
          <router-link :to="adminPreview ? '/admin/settings' : '/home'" class="inline-flex items-center gap-2 text-sm text-gray-500 hover:text-primary-600 dark:text-dark-300 dark:hover:text-primary-400">
            <Icon name="arrowLeft" size="sm" />
            {{ adminPreview ? t('publicTransit.backToSettings') : t('publicTransit.backHome') }}
          </router-link>
          <h1 class="mt-3 text-2xl font-semibold tracking-normal text-gray-950 dark:text-white">
            {{ snapshot?.station.name || t('publicTransit.title') }}
          </h1>
          <p class="mt-1 text-sm text-gray-500 dark:text-dark-300">
            {{ t('publicTransit.subtitle') }}
          </p>
          <div class="mt-3 inline-flex items-center gap-2 rounded-full bg-gray-100 px-3 py-1 text-xs font-medium text-gray-600 dark:bg-dark-800 dark:text-dark-300">
            <span class="h-1.5 w-1.5 rounded-full" :class="monitoringMode === 'v2' ? 'bg-sky-500' : 'bg-emerald-500'" aria-hidden="true"></span>
            {{ snapshot?.monitoring_mode === 'v3' ? t('publicTransit.monitoringModeV3') : monitoringMode === 'v2' ? t('publicTransit.monitoringModeV2') : t('publicTransit.monitoringModeV1') }}
          </div>
        </div>
        <div class="flex flex-wrap gap-2">
          <button class="btn btn-secondary" type="button" @click="copy(snapshotUrl)">
            <Icon name="copy" size="sm" />
            {{ t('publicTransit.copyEndpoint') }}
          </button>
          <a class="btn btn-primary" :href="snapshotUrl" target="_blank" rel="noopener noreferrer">
            <Icon name="externalLink" size="sm" />
            JSON
          </a>
        </div>
      </div>
    </header>

    <main class="mx-auto max-w-7xl px-4 py-6 sm:px-6 lg:px-8">
      <div v-if="loading" class="grid gap-4 md:grid-cols-3">
        <Skeleton v-for="i in 6" :key="i" class="h-28" />
      </div>

      <div v-else-if="error" class="rounded-lg border border-red-200 bg-red-50 p-6 text-red-700 dark:border-red-900/60 dark:bg-red-950/30 dark:text-red-200">
        <div class="flex flex-wrap items-start justify-between gap-4">
          <div class="flex items-start gap-3">
            <Icon name="exclamationCircle" size="lg" class="mt-0.5 shrink-0" />
            <div>
              <h2 class="text-base font-semibold">
                {{ errorNotFound ? t('publicTransit.disabledTitle') : t('common.error') }}
              </h2>
              <p class="mt-1 text-sm">
                {{ errorNotFound ? t('publicTransit.disabledDesc') : error }}
              </p>
            </div>
          </div>
          <button v-if="!errorNotFound" type="button" class="btn btn-secondary btn-sm" @click="loadInitialSnapshot">
            {{ t('common.refresh') }}
          </button>
        </div>
      </div>

      <template v-else-if="snapshot">
        <section class="grid gap-4 lg:grid-cols-4">
          <div class="rounded-lg border border-gray-200 bg-white p-4 dark:border-dark-800 dark:bg-dark-900">
            <p class="text-xs text-gray-500 dark:text-dark-400">{{ t('publicTransit.rechargeRatio') }}</p>
            <p class="mt-2 text-lg font-semibold">{{ snapshot.billing.recharge_ratio }}</p>
          </div>
          <div class="rounded-lg border border-gray-200 bg-white p-4 dark:border-dark-800 dark:bg-dark-900">
            <p class="text-xs text-gray-500 dark:text-dark-400">{{ t('publicTransit.groups') }}</p>
            <p class="mt-2 text-lg font-semibold">{{ snapshot.groups.length }}</p>
          </div>
          <div class="rounded-lg border border-gray-200 bg-white p-4 dark:border-dark-800 dark:bg-dark-900">
            <p class="text-xs text-gray-500 dark:text-dark-400">{{ t('publicTransit.models') }}</p>
            <p class="mt-2 text-lg font-semibold">{{ modelCount }}</p>
          </div>
          <div class="rounded-lg border border-gray-200 bg-white p-4 dark:border-dark-800 dark:bg-dark-900">
            <p class="text-xs text-gray-500 dark:text-dark-400">{{ t('publicTransit.generatedAt') }}</p>
            <p class="mt-2 text-sm font-medium">{{ formatDate(snapshot.generated_at) }}</p>
          </div>
        </section>

        <section class="mt-5 rounded-lg border border-gray-200 bg-white dark:border-dark-800 dark:bg-dark-900">
          <div class="flex flex-col gap-3 border-b border-gray-200 p-4 dark:border-dark-800 md:flex-row md:items-center md:justify-between">
            <div>
              <h2 class="text-base font-semibold">{{ t('publicTransit.modelPricing') }}</h2>
              <p class="mt-1 text-xs text-gray-500 dark:text-dark-400">{{ t('publicTransit.modelPricingHint') }}</p>
            </div>
            <div class="grid w-full gap-2 sm:w-auto sm:grid-cols-[minmax(220px,320px)_160px]">
              <input
                v-model.trim="search"
                type="search"
                class="input h-9 w-full min-w-0"
                :placeholder="t('publicTransit.searchPlaceholder')"
              />
              <select v-model="platformFilter" class="input h-9 w-full min-w-0 pr-8">
                <option value="">{{ t('publicTransit.allPlatforms') }}</option>
                <option v-for="platform in platforms" :key="platform" :value="platform">{{ platform }}</option>
              </select>
            </div>
          </div>
          <div class="overflow-x-auto">
            <table class="min-w-full divide-y divide-gray-200 text-sm dark:divide-dark-800">
              <thead class="bg-gray-50 text-xs uppercase text-gray-500 dark:bg-dark-950 dark:text-dark-400">
                <tr>
                  <th class="px-4 py-3 text-left font-medium">{{ t('publicTransit.group') }}</th>
                  <th class="px-4 py-3 text-left font-medium">{{ t('publicTransit.multiplier') }}</th>
                  <th class="px-4 py-3 text-left font-medium">{{ t('publicTransit.models') }}</th>
                  <th class="px-4 py-3 text-left font-medium">{{ t('publicTransit.availability') }}</th>
                  <th class="px-4 py-3 text-left font-medium">{{ t('publicTransit.totalCacheHitRate') }}</th>
                </tr>
              </thead>
              <tbody class="divide-y divide-gray-100 dark:divide-dark-800">
                <template v-for="row in filteredGroups" :key="row.key">
                  <tr
                    class="cursor-pointer select-none transition-colors hover:bg-gray-50 focus-within:bg-gray-50 dark:hover:bg-dark-800/60 dark:focus-within:bg-dark-800/60"
                    tabindex="0"
                    @click="toggleGroup(row.key)"
                    @keydown.enter.prevent="toggleGroup(row.key)"
                    @keydown.space.prevent="toggleGroup(row.key)"
                  >
                    <td class="px-4 py-3">
                      <div class="flex min-w-56 items-center gap-3 text-left">
                        <Icon
                          :name="expandedGroups.has(row.key) ? 'chevronDown' : 'chevronRight'"
                          size="sm"
                          class="flex-shrink-0 text-gray-400 transition-transform"
                        />
                        <span
                          class="inline-flex h-8 w-8 flex-shrink-0 items-center justify-center rounded-lg"
                          :class="platformIconShellClass(row.group.platform)"
                        >
                          <PlatformIcon :platform="row.group.platform" size="md" />
                        </span>
                        <span class="min-w-0">
                          <span class="block truncate font-medium">{{ row.group.name }}</span>
                          <span class="block truncate text-xs" :class="platformTextClass(row.group.platform)">
                            {{ platformLabel(row.group.platform) }}
                          </span>
                        </span>
                      </div>
                    </td>
                    <td class="px-4 py-3">
                      <span
                        class="inline-flex min-w-[58px] items-center justify-center rounded-full px-2.5 py-1 text-xs font-semibold tabular-nums ring-1"
                        :class="multiplierBadgeClass(row.group.rate_multiplier)"
                      >
                        {{ formatMultiplier(row.group.rate_multiplier) }}
                      </span>
                    </td>
                    <td class="px-4 py-3">
                      <span class="font-medium">{{ row.models.length }}</span>
                    </td>
                    <td class="px-4 py-3 text-xs">
                      <div v-if="row.monitorSummary" class="space-y-1">
                        <span
                          class="inline-flex items-center rounded-full px-2 py-0.5 text-[11px]"
                          :class="monitorFormat.statusBadgeClass(row.monitorSummary.status)"
                        >
                          {{ monitorFormat.statusLabel(row.monitorSummary.status) }}
                        </span>
                        <div class="text-gray-500 dark:text-dark-400">
                          {{ row.monitorSummary.model }}
                        </div>
                      </div>
                      <span v-else class="text-gray-400">-</span>
                    </td>
                    <td class="px-4 py-3 text-xs">
                      <div
                        class="inline-flex min-w-[190px] items-center justify-between gap-3 rounded-lg px-3 py-2 ring-1"
                        :class="cacheUsageBadgeClass(row.group)"
                      >
                        <div class="min-w-0">
                          <div class="font-medium">{{ t('publicTransit.total') }}</div>
                          <div class="mt-0.5 whitespace-nowrap text-[11px] opacity-80">
                            {{ t('publicTransit.cacheHit') }} {{ totalCacheUsageRow(row.group).read }} /
                            {{ t('publicTransit.cacheCreate') }} {{ totalCacheUsageRow(row.group).create }}
                          </div>
                        </div>
                        <span class="shrink-0 text-sm font-semibold tabular-nums">
                          {{ totalCacheUsageRow(row.group).rate }}
                        </span>
                      </div>
                    </td>
                  </tr>
                  <tr v-if="expandedGroups.has(row.key)" class="bg-gray-50/70 dark:bg-dark-950/40">
                    <td colspan="5" class="px-4 py-4">
                      <div v-if="row.models.length > 0" class="overflow-x-auto rounded-lg border border-gray-200 bg-white dark:border-dark-800 dark:bg-dark-900">
                        <table class="min-w-[1120px] text-xs">
                          <thead class="bg-gray-50 text-gray-500 dark:bg-dark-950 dark:text-dark-400">
                            <tr>
                              <th class="min-w-[220px] whitespace-nowrap px-3 py-2 text-left font-medium">{{ t('publicTransit.model') }}</th>
                              <th class="whitespace-nowrap px-3 py-2 text-left font-medium">{{ t('publicTransit.billingMode') }}</th>
                              <th class="whitespace-nowrap px-3 py-2 text-left font-medium">{{ t('publicTransit.priceSource') }}</th>
                              <th class="whitespace-nowrap px-3 py-2 text-left font-medium">{{ t('publicTransit.inputPrice') }}</th>
                              <th class="whitespace-nowrap px-3 py-2 text-left font-medium">{{ t('publicTransit.outputPrice') }}</th>
                              <th class="whitespace-nowrap px-3 py-2 text-left font-medium">{{ t('publicTransit.cacheInputPrice') }}</th>
                              <th class="whitespace-nowrap px-3 py-2 text-left font-medium">{{ t('publicTransit.cacheCreatePrice') }}</th>
                              <th class="min-w-[180px] whitespace-nowrap px-3 py-2 text-left font-medium">{{ t('publicTransit.perRequestPrice') }}</th>
                            </tr>
                          </thead>
                          <tbody class="divide-y divide-gray-100 dark:divide-dark-800">
                            <tr v-for="model in row.models" :key="`${row.key}:${model.standard_model}`">
                              <td class="px-3 py-2 font-mono">
                                <span class="block truncate" :title="model.standard_model">{{ model.standard_model }}</span>
                              </td>
                              <td class="px-3 py-2 whitespace-nowrap">{{ formatBillingMode(model.billing_mode) }}</td>
                              <td class="whitespace-nowrap px-3 py-2">{{ formatPriceSource(model.price_source) }}</td>
                              <td class="whitespace-nowrap px-3 py-2 font-mono tabular-nums">{{ formatModelTokenPrice(model, model.price?.input_usd_per_token) }}</td>
                              <td class="whitespace-nowrap px-3 py-2 font-mono tabular-nums">{{ formatModelTokenPrice(model, model.price?.output_usd_per_token) }}</td>
                              <td class="whitespace-nowrap px-3 py-2 font-mono tabular-nums">{{ formatModelTokenPrice(model, model.price?.cache_read_usd_per_token) }}</td>
                              <td class="whitespace-nowrap px-3 py-2 font-mono tabular-nums">{{ formatModelTokenPrice(model, model.price?.cache_write_usd_per_token) }}</td>
                              <td class="px-3 py-2">
                                <div v-if="requestPriceParts(model).length > 0" class="flex flex-wrap gap-1 font-mono tabular-nums">
                                  <div
                                    v-for="part in requestPriceParts(model)"
                                    :key="part.label"
                                    class="inline-flex min-w-0 items-center gap-1 rounded bg-gray-100 px-1.5 py-0.5 dark:bg-dark-800"
                                  >
                                    <span class="shrink-0 text-gray-500 dark:text-dark-400">{{ part.label }}</span>
                                    <span class="min-w-0 truncate" :title="part.value">{{ part.value }}</span>
                                  </div>
                                </div>
                                <span v-else class="font-mono text-gray-500 dark:text-dark-400">-</span>
                              </td>
                            </tr>
                          </tbody>
                        </table>
                      </div>
                      <div v-else class="rounded-lg border border-dashed border-gray-200 bg-white p-4 text-sm text-gray-500 dark:border-dark-800 dark:bg-dark-900 dark:text-dark-400">
                        {{ t('publicTransit.emptyGroupModels') }}
                      </div>
                    </td>
                  </tr>
                </template>
                <tr v-if="filteredGroups.length === 0">
                  <td colspan="5" class="px-4 py-10 text-center text-sm text-gray-500 dark:text-dark-400">
                    {{ t('publicTransit.emptyModels') }}
                  </td>
                </tr>
              </tbody>
            </table>
          </div>
        </section>

        <section v-if="monitoringMode === 'v1'" class="mt-5 rounded-lg border border-gray-200 bg-white dark:border-dark-800 dark:bg-dark-900">
          <div class="flex flex-col gap-3 border-b border-gray-200 p-4 dark:border-dark-800 md:flex-row md:items-center md:justify-between">
            <div>
              <h2 class="text-base font-semibold">{{ t('publicTransit.monitoring') }}</h2>
              <p class="mt-1 text-xs text-gray-500 dark:text-dark-400">{{ t('publicTransit.monitoringHint') }}</p>
            </div>
            <div class="inline-flex w-fit rounded-lg border border-gray-200 bg-gray-50 p-1 dark:border-dark-700 dark:bg-dark-950">
              <button
                v-for="win in monitorWindows"
                :key="win"
                type="button"
                :class="[
                  'rounded-md px-3 py-1.5 text-xs font-medium transition-colors',
                  monitorWindow === win
                    ? 'bg-white text-gray-900 shadow-sm dark:bg-dark-800 dark:text-white'
                    : 'text-gray-500 hover:text-gray-800 dark:text-dark-300 dark:hover:text-white'
                ]"
                @click="monitorWindow = win"
              >
                {{ t(`channelStatus.windowTab.${win}`) }}
              </button>
            </div>
          </div>
          <div class="p-4">
            <div class="public-monitor-grid">
              <MonitorCardGrid
                :items="publicMonitorViews"
                :window="monitorWindow"
                :countdown-seconds="0"
                :loading="false"
                :detail-cache="publicMonitorDetailCache"
                @card-click="openMonitorDetail"
              />
            </div>
          </div>
        </section>

        <PublicPassiveMonitorPanel
          v-else-if="monitoringMode === 'v2'"
          class="mt-5"
          :monitoring="passiveMonitoring"
          :groups="snapshot.groups"
          :range="passiveRange"
          :loading="loading || passiveLoading"
          :error="passiveError"
          @update:range="setPassiveRange"
        />

        <p class="mt-4 text-xs leading-relaxed text-gray-500 dark:text-dark-400">
          {{ t('publicTransit.publicNote') }}
        </p>
      </template>
    </main>

    <BaseDialog
      :show="showMonitorDetail"
      :title="selectedMonitorDetail?.name || t('channelStatus.detailTitle')"
      width="wide"
      @close="showMonitorDetail = false"
    >
      <div v-if="selectedMonitorDetail" class="overflow-x-auto">
        <table class="w-full text-left text-sm">
          <thead class="border-b border-gray-200 dark:border-dark-700">
            <tr class="text-xs uppercase tracking-wider text-gray-500 dark:text-gray-400">
              <th class="py-2 pr-3">{{ t('channelStatus.detailColumns.model') }}</th>
              <th class="py-2 pr-3">{{ t('channelStatus.detailColumns.latestStatus') }}</th>
              <th class="py-2 pr-3">{{ t('channelStatus.detailColumns.latestLatency') }}</th>
              <th class="py-2 pr-3">{{ t('channelStatus.detailColumns.availability7d') }}</th>
              <th class="py-2 pr-3">{{ t('channelStatus.detailColumns.availability15d') }}</th>
              <th class="py-2 pr-3">{{ t('channelStatus.detailColumns.availability30d') }}</th>
              <th class="py-2 pr-3">{{ t('channelStatus.detailColumns.avgLatency7d') }}</th>
            </tr>
          </thead>
          <tbody>
            <tr
              v-for="m in selectedMonitorDetail.models"
              :key="m.model"
              class="border-b border-gray-100 dark:border-dark-800"
            >
              <td class="py-2 pr-3 font-medium text-gray-900 dark:text-gray-100">{{ m.model }}</td>
              <td class="py-2 pr-3">
                <span
                  class="inline-flex items-center rounded-full px-2 py-0.5 text-[11px]"
                  :class="monitorFormat.statusBadgeClass(m.latest_status)"
                >
                  {{ monitorFormat.statusLabel(m.latest_status) }}
                </span>
              </td>
              <td class="py-2 pr-3 text-gray-700 dark:text-gray-300">{{ monitorFormat.formatLatency(m.latest_latency_ms) }}</td>
              <td class="py-2 pr-3 text-gray-700 dark:text-gray-300">{{ monitorFormat.formatPercent(m.availability_7d) }}</td>
              <td class="py-2 pr-3 text-gray-700 dark:text-gray-300">{{ monitorFormat.formatPercent(m.availability_15d) }}</td>
              <td class="py-2 pr-3 text-gray-700 dark:text-gray-300">{{ monitorFormat.formatPercent(m.availability_30d) }}</td>
              <td class="py-2 pr-3 text-gray-700 dark:text-gray-300">{{ monitorFormat.formatLatency(m.avg_latency_7d_ms) }}</td>
            </tr>
          </tbody>
        </table>
      </div>

      <template #footer>
        <div class="flex justify-end">
          <button type="button" class="btn btn-secondary" @click="showMonitorDetail = false">
            {{ t('channelStatus.closeDetail') }}
          </button>
        </div>
      </template>
    </BaseDialog>
  </div>
</template>

<script setup lang="ts">
/**
 * [INPUT]: 依赖 getPublicTransitSnapshotAuto、publicTransitFormat、MonitorCardGrid、PublicPassiveMonitorPanel 与 useChannelMonitorFormat
 * [OUTPUT]: 渲染标准化公开中转披露页（公开分组倍率、模型单价、缓存命中率与 V1/V2/V3 可用性监控）
 * [POS]: views/public 的公开资料页主视图，同时供 /public/transit 访客页与 /admin/public-transit 后台预览页复用
 * [PROTOCOL]: Update this header on change, then check GEMINI.md
 */
import { computed, onMounted, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import Skeleton from '@/components/common/Skeleton.vue'
import BaseDialog from '@/components/common/BaseDialog.vue'
import PlatformIcon from '@/components/common/PlatformIcon.vue'
import MonitorCardGrid from '@/components/user/monitor/MonitorCardGrid.vue'
import PublicPassiveMonitorPanel from '@/features/channel-monitor-v2/PublicPassiveMonitorPanel.vue'
import { useClipboard } from '@/composables/useClipboard'
import { useChannelMonitorFormat } from '@/composables/useChannelMonitorFormat'
import type { UserMonitorDetail, UserMonitorView } from '@/api/channelMonitor'
import {
  getPublicTransitSnapshotAuto,
  type PublicTransitGroup,
  type PublicTransitModel,
  type PublicTransitMonitor,
  type PublicTransitSnapshot,
  type PublicTransitSnapshotV2
} from '@/api/publicTransit'
import {
  cacheUsageBadgeClass,
  formatCompactUsd,
  formatDate,
  formatModelTokenPrice,
  formatMultiplier,
  formatPrice,
  multiplierBadgeClass,
  normalizeStatus,
  platformIconShellClass,
  platformLabel,
  platformTextClass,
  publicMonitorToUserDetail,
  publicMonitorToUserView,
  totalCacheUsageRow
} from './publicTransitFormat'

const props = defineProps<{ adminPreview?: boolean }>()
const adminPreview = computed(() => props.adminPreview === true)

const { t } = useI18n()
const { copyToClipboard } = useClipboard()
const monitorFormat = useChannelMonitorFormat()

const snapshot = ref<PublicTransitSnapshot | null>(null)
const passiveSnapshot = ref<PublicTransitSnapshotV2 | null>(null)
const loading = ref(true)
const error = ref('')
const passiveError = ref('')
const passiveLoading = ref(false)
const search = ref('')
const platformFilter = ref('')
const expandedGroups = ref<Set<string>>(new Set())
const monitorWindow = ref<'7d' | '15d' | '30d'>('7d')
const monitorWindows = ['7d', '15d', '30d'] as const
type PassiveRange = '90m' | '24h' | '7d' | '30d'
const passiveRange = ref<PassiveRange>('24h')
const showMonitorDetail = ref(false)
const selectedMonitorId = ref<number | null>(null)

// ============================================================================
// 快照派生视图状态与监控模式识别
// ============================================================================

const snapshotUrl = computed(() => snapshot.value?.endpoints.snapshot_url || `${window.location.origin}/api/public/transit/snapshot`)
const passiveMonitoring = computed(() => passiveSnapshot.value?.passive_monitoring || null)
const monitoringMode = computed<'v1' | 'v2'>(() => {
  const mode = snapshot.value?.monitoring_mode || passiveSnapshot.value?.monitoring_mode
  return mode === 'v2' || mode === 'v3' ? 'v2' : 'v1'
})

const modelCount = computed(() => {
  return (snapshot.value?.groups || []).reduce((total, group) => total + (group.models?.length || 0), 0)
})
const platforms = computed(() => Array.from(new Set((snapshot.value?.groups || []).map((group) => group.platform))).sort())
const monitorByGroup = computed(() => {
  const out = new Map<string, PublicTransitMonitor>()
  for (const item of snapshot.value?.monitoring || []) {
    if (!item.group_name) continue
    out.set(groupKey({ name: item.group_name, platform: item.provider } as PublicTransitGroup), item)
    out.set(item.group_name.toLowerCase(), item)
  }
  return out
})
const filteredGroups = computed(() => {
  const q = search.value.toLowerCase()
  return (snapshot.value?.groups || []).flatMap((group) => {
    const models = group.models || []
    const matchedModels = !q
      ? models
      : models.filter((model) => model.standard_model.toLowerCase().includes(q))
    const matchesSearch =
      !q ||
      group.name.toLowerCase().includes(q) ||
      group.platform.toLowerCase().includes(q) ||
      matchedModels.length > 0
    if ((!platformFilter.value || group.platform === platformFilter.value) && matchesSearch) {
      const key = groupKey(group)
      return [{
        key,
        group,
        models: q && !group.name.toLowerCase().includes(q) && !group.platform.toLowerCase().includes(q)
          ? matchedModels
          : models,
        monitorSummary: monitorSummaryForGroup(group)
      }]
    }
    return []
  })
})

const publicMonitorViews = computed<UserMonitorView[]>(() => {
  return (snapshot.value?.monitoring || []).map((item, index) => publicMonitorToUserView(item, index + 1))
})

const publicMonitorDetailCache = computed<Record<number, UserMonitorDetail>>(() => {
  const out: Record<number, UserMonitorDetail> = {}
  for (const [index, item] of (snapshot.value?.monitoring || []).entries()) {
    const id = index + 1
    out[id] = publicMonitorToUserDetail(item, id)
  }
  return out
})

const selectedMonitorDetail = computed(() => {
  if (selectedMonitorId.value == null) return null
  return publicMonitorDetailCache.value[selectedMonitorId.value] || null
})

// ============================================================================
// 异步加载、价格格式化与适配器转换
// ============================================================================

let passiveRequestSeq = 0

function setPassiveRange(range: PassiveRange) {
  if (passiveRange.value === range) return
  passiveRange.value = range
  void reloadPassive()
}

async function reloadPassive() {
  const reqSeq = ++passiveRequestSeq
  passiveLoading.value = true
  try {
    const result = await getPublicTransitSnapshotAuto({
      range: passiveRange.value,
      cacheBust: adminPreview.value ? Date.now() : undefined
    })
    if (reqSeq !== passiveRequestSeq) return
    snapshot.value = result
    passiveSnapshot.value = 'passive_monitoring' in result ? result : null
    passiveError.value = ''
  } catch (reason) {
    if (reqSeq !== passiveRequestSeq) return
    passiveError.value = reason instanceof Error ? reason.message : String(reason)
  } finally {
    if (reqSeq === passiveRequestSeq) {
      passiveLoading.value = false
    }
  }
}

function requestPriceParts(model: PublicTransitModel) {
  const parts: Array<{ label: string; value: string }> = []
  if (model.price?.per_request_usd != null) {
    parts.push({ label: t('publicTransit.billingPerRequest'), value: formatCompactUsd(model.price.per_request_usd) })
  }
  const imagePrices = model.price?.image_size_prices || {}
  for (const size of ['1k', '2k', '4k']) {
    const value = imagePrices[size]
    if (value != null) {
      parts.push({ label: size.toUpperCase(), value: formatPrice(value) })
    }
  }
  return parts
}

function formatBillingMode(value?: string) {
  if (value === 'per_request') return t('publicTransit.billingPerRequest')
  if (value === 'token') return t('publicTransit.billingToken')
  return value || '-'
}

function formatPriceSource(value?: string) {
  if (value === 'custom') return t('publicTransit.priceSourceCustom')
  if (value === 'standard') return t('publicTransit.priceSourceStandard')
  if (value === 'unknown') return t('publicTransit.priceSourceUnknown')
  return value || '-'
}

function groupKey(group: Pick<PublicTransitGroup, 'name' | 'platform'>) {
  return `${group.platform}:${group.name}`
}

function toggleGroup(key: string) {
  const next = new Set(expandedGroups.value)
  if (next.has(key)) {
    next.delete(key)
  } else {
    next.add(key)
  }
  expandedGroups.value = next
}

function monitorSummaryForGroup(group: PublicTransitGroup) {
  const item = monitorByGroup.value.get(groupKey(group)) || monitorByGroup.value.get(group.name.toLowerCase())
  if (!item) return null
  return {
    status: normalizeStatus(item.primary_status),
    model: item.primary_model
  }
}

function openMonitorDetail(item: UserMonitorView) {
  selectedMonitorId.value = item.id
  showMonitorDetail.value = true
}

async function copy(value: string) {
  await copyToClipboard(value)
}

const errorNotFound = ref(false)

async function loadInitialSnapshot() {
  const reqSeq = ++passiveRequestSeq
  loading.value = true
  error.value = ''
  errorNotFound.value = false
  passiveError.value = ''
  const previewCacheBust = adminPreview.value ? Date.now() : undefined
  try {
    const result = await getPublicTransitSnapshotAuto({
      range: passiveRange.value,
      cacheBust: previewCacheBust
    })
    if (reqSeq !== passiveRequestSeq) return
    snapshot.value = result
    if ('passive_monitoring' in result) {
      passiveSnapshot.value = result
    }
  } catch (reason: unknown) {
    if (reqSeq !== passiveRequestSeq) return
    const status = (reason as { response?: { status?: number }; status?: number })?.response?.status
      ?? (reason as { status?: number })?.status
    errorNotFound.value = status === 404 || status === 403
    error.value = reason instanceof Error ? reason.message : String(reason)
  } finally {
    if (reqSeq === passiveRequestSeq) {
      loading.value = false
    }
  }
}

onMounted(() => {
  void loadInitialSnapshot()
})
</script>

<style scoped>
.public-monitor-grid :deep(> div > .grid) {
  grid-template-columns: repeat(auto-fit, minmax(320px, 380px));
}

@media (max-width: 640px) {
  .public-monitor-grid :deep(> div > .grid) {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
