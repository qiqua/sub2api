<template>
  <section
    ref="galleryRootRef"
    class="rounded-2xl border border-gray-200/80 bg-white/95 p-5 shadow-sm transition-colors dark:border-dark-700/80 dark:bg-dark-800/90"
  >
    <!-- Header -->
    <div class="flex flex-wrap items-center justify-between gap-3">
      <div class="flex flex-wrap items-center gap-2.5">
        <h2 class="text-base font-semibold tracking-tight text-gray-900 dark:text-white">
          {{ t('pelicanShowcase.title') }}
        </h2>
        <span
          class="inline-flex items-center gap-1.5 rounded-full px-2.5 py-0.5 text-xs font-medium"
          :class="
            state.interval_minutes === 0 && !state.running
              ? 'bg-gray-100 text-gray-600 dark:bg-dark-700 dark:text-dark-300'
              : 'bg-emerald-50 text-emerald-700 dark:bg-emerald-950/50 dark:text-emerald-300'
          "
        >
          <span
            class="h-1.5 w-1.5 rounded-full"
            :class="
              state.running
                ? 'animate-ping bg-amber-500'
                : state.interval_minutes === 0
                  ? 'bg-gray-400'
                  : 'bg-emerald-500'
            "
          />
          <template v-if="state.running">
            {{ t('pelicanShowcase.runningStatus', { model: state.running_model || t('pelicanShowcase.runningModelFallback') }) }}
          </template>
          <template v-else-if="state.interval_minutes === 0">
            {{ t('pelicanShowcase.pausedStatus', { count: state.models.length }) }}
          </template>
          <template v-else>
            {{ t('pelicanShowcase.scheduledStatus', { interval: intervalShortLabel, count: state.models.length }) }}
          </template>
        </span>
      </div>

      <div class="flex flex-wrap items-center gap-2.5 text-xs text-gray-500 dark:text-dark-400">
        <span class="hidden sm:inline">
          {{ scheduleSubtitle }}
        </span>

        <div class="flex flex-wrap items-center gap-1.5">
          <select
            v-if="authStore.isAdmin"
            :value="state.interval_minutes"
            :title="t('pelicanShowcase.frequencyTitle')"
            :aria-label="t('pelicanShowcase.frequencyTitle')"
            class="rounded-lg border border-gray-200 bg-gray-50 px-2 py-1 text-xs text-gray-700 outline-none focus:border-primary-500 disabled:opacity-50 dark:border-dark-600 dark:bg-dark-900 dark:text-dark-200"
            :disabled="savingInterval"
            @change="handleIntervalChange"
          >
            <option v-for="opt in intervalOptions" :key="opt.value" :value="opt.value">
              {{ t('pelicanShowcase.frequencyPrefix', { label: t(opt.labelKey) }) }}
            </option>
          </select>

          <select
            v-if="authStore.isAdmin"
            v-model="selectedTriggerModel"
            class="rounded-lg border border-gray-200 bg-gray-50 px-2 py-1 text-xs text-gray-700 outline-none focus:border-primary-500 dark:border-dark-600 dark:bg-dark-900 dark:text-dark-200"
            :disabled="triggering || state.running"
          >
            <option value="">{{ t('pelicanShowcase.nextRound', { model: state.next_model || t('pelicanShowcase.autoModel') }) }}</option>
            <option v-for="m in state.models" :key="m" :value="m">{{ m }}</option>
            <option value="all">{{ t('pelicanShowcase.testAllModels') }}</option>
          </select>

          <button
            v-if="authStore.isAdmin"
            type="button"
            class="inline-flex items-center gap-1 rounded-lg border border-primary-200 bg-primary-50 px-2.5 py-1 text-xs font-medium text-primary-700 transition hover:bg-primary-100 disabled:cursor-not-allowed disabled:opacity-50 dark:border-primary-800/60 dark:bg-primary-950/40 dark:text-primary-300 dark:hover:bg-primary-900/50"
            :disabled="triggering || state.running"
            @click="handleTrigger"
          >
            <svg
              v-if="triggering || state.running"
              class="h-3.5 w-3.5 animate-spin"
              viewBox="0 0 24 24"
              fill="none"
              stroke="currentColor"
              stroke-width="2"
            >
              <path stroke-linecap="round" d="M21 12a9 9 0 1 1-6.219-8.56" />
            </svg>
            <svg
              v-else
              class="h-3.5 w-3.5"
              viewBox="0 0 24 24"
              fill="none"
              stroke="currentColor"
              stroke-width="2"
            >
              <polygon points="6 4 20 12 6 20 6 4" fill="currentColor" stroke="none" />
            </svg>
            <span>{{ state.running ? t('pelicanShowcase.generating') : t('pelicanShowcase.triggerNow') }}</span>
          </button>

          <button
            type="button"
            class="inline-flex items-center justify-center rounded-lg border border-gray-200 p-1 text-gray-500 transition hover:bg-gray-100 hover:text-gray-700 dark:border-dark-600 dark:text-dark-300 dark:hover:bg-dark-700"
            :title="t('pelicanShowcase.refreshTitle')"
            :disabled="loading"
            @click="loadShowcase(false)"
          >
            <svg
              class="h-3.5 w-3.5"
              :class="{ 'animate-spin': loading }"
              viewBox="0 0 24 24"
              fill="none"
              stroke="currentColor"
              stroke-width="2"
            >
              <path stroke-linecap="round" stroke-linejoin="round" d="M4 4v5h.582m15.356 2A8.001 8.001 0 0 0 4.582 9m0 0H9m11 11v-5h-.581m0 0a8.003 8.003 0 0 1-15.357-2m15.357 2H15" />
            </svg>
          </button>
        </div>
      </div>
    </div>

    <p v-if="authStore.isAdmin && state.last_error" class="mt-2.5 rounded-lg bg-amber-50 px-3 py-1.5 text-xs text-amber-700 dark:bg-amber-950/40 dark:text-amber-300">
      {{ t('pelicanShowcase.lastError', { error: state.last_error }) }}
    </p>

    <!-- Loading skeleton -->
    <div v-if="loading && state.total_count === 0" class="mt-4 grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-4">
      <div
        v-for="n in 4"
        :key="n"
        class="aspect-[16/10] animate-pulse rounded-xl bg-gray-100 dark:bg-dark-700/60"
      />
    </div>

    <!-- Empty state -->
    <div
      v-else-if="visibleGroups.length === 0"
      class="mt-4 rounded-xl border border-dashed border-gray-200 py-10 text-center text-sm text-gray-500 dark:border-dark-700 dark:text-dark-400"
    >
      {{ state.interval_minutes === 0 ? t('pelicanShowcase.emptyPaused') : t('pelicanShowcase.emptyScheduled', { interval: intervalShortLabel }) }}
    </div>

    <!-- Grouped Artwork Rows -->
    <div v-else class="mt-4 space-y-5">
      <div v-for="group in visibleGroups" :key="group.model">
        <div class="mb-2.5 flex items-center justify-between gap-2">
          <div class="flex items-center gap-2">
            <span class="font-mono text-xs font-semibold text-gray-700 dark:text-dark-200">
              {{ group.model }}
            </span>
            <span class="text-[11px] text-gray-400 dark:text-dark-500">
              {{ t('pelicanShowcase.recentCount', { count: group.items.length }) }}
            </span>
          </div>
          <span
            v-if="group.items[0]"
            class="text-[11px] text-gray-400 dark:text-dark-500"
          >
            {{ t('pelicanShowcase.latestAt', { time: formatRelativeTime(group.items[0].created_at) }) }}
          </span>
        </div>

        <div
          v-if="group.items.length === 0"
          class="rounded-xl border border-dashed border-gray-200/80 px-4 py-5 text-xs text-gray-400 dark:border-dark-700 dark:text-dark-500"
        >
          {{ t('pelicanShowcase.waitingRotation') }}
        </div>

        <div
          v-else
          class="grid grid-cols-1 gap-3.5 sm:grid-cols-2 md:grid-cols-3 lg:grid-cols-4 xl:grid-cols-5"
        >
          <button
            v-for="item in group.items"
            :key="item.id"
            type="button"
            class="group flex flex-col overflow-hidden rounded-xl border border-gray-200/80 bg-gray-50/70 text-left transition-[transform,box-shadow,border-color] duration-200 hover:-translate-y-0.5 hover:border-primary-300 hover:shadow-md focus:outline-none focus:ring-2 focus:ring-primary-500/40 dark:border-dark-700 dark:bg-dark-900/60 dark:hover:border-primary-700"
            @click="openModal(item)"
          >
            <!-- Scaled 16:10 sandboxed static-frame thumbnail (full 60fps animation runs in modal) -->
            <div
              class="relative aspect-[16/10] w-full overflow-hidden bg-gradient-to-b from-sky-50 to-emerald-50 dark:from-dark-900 dark:to-dark-800"
              style="contain: strict"
            >
              <iframe
                v-if="(item.render_url || item.html) && shouldMountThumb(item.id)"
                :src="previewRenderURL(item)"
                :srcdoc="item.render_url ? undefined : item.html"
                sandbox="allow-scripts"
                referrerpolicy="no-referrer"
                loading="lazy"
                tabindex="-1"
                :title="`${item.model} - ${item.title}`"
                class="pointer-events-none absolute left-0 top-0 h-[160%] w-[160%] origin-top-left scale-[0.625] border-0"
              />
              <div
                v-else-if="item.render_url || item.html"
                class="flex h-full w-full items-center justify-center bg-gradient-to-br from-sky-50/90 via-white/60 to-emerald-50/90 text-[11px] text-gray-400 dark:from-dark-900 dark:via-dark-800/80 dark:to-dark-900 dark:text-dark-400"
              >
                {{ t('pelicanShowcase.preparingPreview') }}
              </div>
              <div
                v-else
                class="flex h-full w-full items-center justify-center text-xs text-gray-400"
              >
                {{ t('pelicanShowcase.clickToLoad') }}
              </div>

              <!-- Hover play overlay -->
              <div
                class="pointer-events-none absolute inset-0 flex items-center justify-center bg-black/0 opacity-0 transition group-hover:bg-black/15 group-hover:opacity-100"
              >
                <span
                  class="inline-flex items-center gap-1 rounded-full bg-white/95 px-2.5 py-1 text-[11px] font-medium text-gray-800 shadow-sm dark:bg-dark-800/95 dark:text-white"
                >
                  {{ t('pelicanShowcase.openAnimation') }}
                </span>
              </div>

              <!-- Duration chip -->
              <span
                v-if="item.duration_ms > 0"
                class="pointer-events-none absolute right-2 top-2 rounded-md bg-white/95 px-1.5 py-0.5 font-mono text-[10px] font-medium text-gray-700 shadow-xs dark:bg-dark-900/95 dark:text-dark-200"
              >
                {{ formatSeconds(item.duration_ms) }}
              </span>
            </div>

            <!-- Footer caption -->
            <div class="flex items-center justify-between gap-2 px-2.5 py-2">
              <span class="truncate text-xs text-gray-700 dark:text-dark-200">
                {{ item.title || t('pelicanShowcase.defaultWorkTitle') }} · {{ formatRelativeTime(item.created_at) }}
              </span>
            </div>
          </button>
        </div>
      </div>
    </div>

    <!-- Fullscreen Interactive Modal -->
    <Teleport to="body">
      <div
        v-if="activeItem"
        class="fixed inset-0 z-50 flex items-center justify-center bg-black/65 p-3 backdrop-blur-xs sm:p-6"
        @click.self="closeModal"
      >
        <div
          class="flex h-[88vh] w-full max-w-5xl flex-col overflow-hidden rounded-2xl border border-gray-200 bg-white shadow-2xl dark:border-dark-700 dark:bg-dark-900"
        >
          <!-- Modal Header -->
          <div class="flex flex-wrap items-center justify-between gap-2 border-b border-gray-200 px-4 py-3 dark:border-dark-700">
            <div class="flex flex-wrap items-center gap-2">
              <span class="rounded-md bg-primary-50 px-2 py-0.5 font-mono text-xs font-semibold text-primary-700 dark:bg-primary-950/60 dark:text-primary-300">
                {{ activeItem.model }}
              </span>
              <span class="text-sm font-semibold text-gray-900 dark:text-white">
                {{ activeItem.title || t('pelicanShowcase.defaultWorkTitle') }}
              </span>
              <span class="text-xs text-gray-500 dark:text-dark-400">
                {{ formatFullTime(activeItem.created_at) }}
              </span>
              <span
                v-if="activeItem.duration_ms > 0"
                class="rounded bg-gray-100 px-1.5 py-0.5 font-mono text-[11px] text-gray-600 dark:bg-dark-800 dark:text-dark-300"
              >
                {{ t('pelicanShowcase.timingSummary', { ttft: formatSeconds(activeItem.first_token_ms), duration: formatSeconds(activeItem.duration_ms) }) }}
              </span>
            </div>

            <div class="flex items-center gap-1.5">
              <button
                type="button"
                class="rounded-lg border border-gray-200 px-2 py-1 text-xs text-gray-600 transition hover:bg-gray-100 disabled:opacity-40 dark:border-dark-700 dark:text-dark-300 dark:hover:bg-dark-800"
                :disabled="activeFlatIndex <= 0"
                @click="stepActive(-1)"
              >
                {{ t('pelicanShowcase.prevItem') }}
              </button>
              <button
                type="button"
                class="rounded-lg border border-gray-200 px-2 py-1 text-xs text-gray-600 transition hover:bg-gray-100 disabled:opacity-40 dark:border-dark-700 dark:text-dark-300 dark:hover:bg-dark-800"
                :disabled="activeFlatIndex < 0 || activeFlatIndex >= flatItems.length - 1"
                @click="stepActive(1)"
              >
                {{ t('pelicanShowcase.nextItem') }}
              </button>
              <button
                type="button"
                class="rounded-lg border border-gray-200 px-2.5 py-1 text-xs text-gray-700 transition hover:bg-gray-100 dark:border-dark-700 dark:text-dark-200 dark:hover:bg-dark-800"
                @click="toggleSource"
              >
                {{ showSource ? t('pelicanShowcase.viewAnimation') : t('pelicanShowcase.viewSource') }}
              </button>
              <button
                type="button"
                class="rounded-lg border border-gray-200 px-2.5 py-1 text-xs text-gray-700 transition hover:bg-gray-100 dark:border-dark-700 dark:text-dark-200 dark:hover:bg-dark-800"
                @click="copyActiveHTML"
              >
                {{ t('pelicanShowcase.copyHtml') }}
              </button>
              <button
                type="button"
                class="ml-1 rounded-lg p-1 text-gray-500 transition hover:bg-gray-100 hover:text-gray-800 dark:text-dark-400 dark:hover:bg-dark-800 dark:hover:text-white"
                :aria-label="t('pelicanShowcase.closeModal')"
                @click="closeModal"
              >
                <svg class="h-5 w-5" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
                  <path stroke-linecap="round" stroke-linejoin="round" d="M6 18 18 6M6 6l12 12" />
                </svg>
              </button>
            </div>
          </div>

          <!-- Modal Body -->
          <div class="relative flex-1 overflow-hidden bg-sky-50/40 dark:bg-dark-950">
            <div v-if="modalLoading" class="flex h-full items-center justify-center text-sm text-gray-500">
              {{ t('pelicanShowcase.loadingContent') }}
            </div>
            <pre
              v-else-if="showSource"
              class="h-full w-full overflow-auto bg-gray-950 p-4 font-mono text-xs leading-relaxed text-emerald-300"
            ><code>{{ activeHTML }}</code></pre>
            <iframe
              v-else
              :key="activeItem.id"
              :src="activeItem.render_url || undefined"
              :srcdoc="activeItem.render_url ? undefined : activeHTML"
              sandbox="allow-scripts"
              referrerpolicy="no-referrer"
              :title="`${activeItem.model} - ${activeItem.title}`"
              class="h-full w-full border-0 bg-white"
            />
          </div>
        </div>
      </div>
    </Teleport>
  </section>
</template>

<script setup lang="ts">
/**
 * [INPUT]: 依赖 pelicanShowcaseAPI、useAuthStore、useAppStore 与 vue-i18n
 * [OUTPUT]: 渲染 CSP 隔离沙箱鹈鹕基准作品画廊（静态首帧零 CPU 缩略图错峰挂载 + 全屏 60fps 动画与源码检视）
 * [POS]: components/user/monitor 的模型真伪可视化验证卡片，嵌入管理端与用户端渠道监控页
 * [PROTOCOL]: Update this header on change, then check GEMINI.md
 */
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { getActivePinia } from 'pinia'
import { useI18n } from 'vue-i18n'
import { useAuthStore } from '@/stores/auth'
import { useAppStore } from '@/stores/app'
import { extractApiErrorMessage } from '@/utils/apiError'
import {
  PELICAN_INTERVAL_OPTIONS,
  getPelicanShowcaseHTML,
  listPelicanShowcase,
  triggerPelicanShowcase,
  updatePelicanShowcaseSettings,
  type PelicanShowcaseItem,
  type PelicanShowcaseListResponse
} from '@/api/admin/pelicanShowcase'

const { t, locale } = useI18n()
const authStore = getActivePinia()
  ? useAuthStore()
  : ({ isAdmin: false } as ReturnType<typeof useAuthStore>)
const appStore = useAppStore()

const loading = ref(false)
const triggering = ref(false)
const savingInterval = ref(false)
const selectedTriggerModel = ref('')
const intervalOptions = PELICAN_INTERVAL_OPTIONS
const activeItem = ref<PelicanShowcaseItem | null>(null)
const activeHTML = ref('')
const modalLoading = ref(false)
const showSource = ref(false)
const nowTick = ref(Date.now())

const state = ref<PelicanShowcaseListResponse>({
  interval_minutes: 30,
  models: [],
  next_model: '',
  running: false,
  running_model: '',
  last_run_at: '',
  last_model: '',
  last_error: '',
  total_count: 0,
  groups: []
})

// ============================================================================
// 错峰挂载预算与轮询状态派生
// ============================================================================

const intervalShortLabel = computed(() => {
  const m = state.value.interval_minutes
  if (m === 0) return t('pelicanShowcase.intervals.paused')
  if (m >= 60 && m % 60 === 0) return t('pelicanShowcase.everyHours', { n: m / 60 })
  return t('pelicanShowcase.everyMinutes', { n: m })
})

const scheduleSubtitle = computed(() => {
  if (state.value.interval_minutes === 0) {
    return authStore.isAdmin
      ? t('pelicanShowcase.pausedAdminHint')
      : t('pelicanShowcase.pausedUserHint')
  }
  return t('pelicanShowcase.scheduledHint', { interval: intervalShortLabel.value })
})

const visibleGroups = computed(() => state.value.groups || [])
const flatItems = computed(() =>
  visibleGroups.value.flatMap((g) => g.items || [])
)
const flatIndexMap = computed(() => {
  const map = new Map<string, number>()
  flatItems.value.forEach((it, idx) => map.set(it.id, idx))
  return map
})
const activeFlatIndex = computed(() => {
  if (!activeItem.value) return -1
  return flatItems.value.findIndex((it) => it.id === activeItem.value?.id)
})

const galleryRootRef = ref<HTMLElement | null>(null)
const galleryVisible = ref(false)
const mountedThumbBudget = ref(2)

let refreshTimer: number | null = null
let fastPollTimer: number | null = null
let tickTimer: number | null = null
let staggerTimer: number | null = null
let galleryObserver: IntersectionObserver | null = null

function shouldMountThumb(itemId: string): boolean {
  if (!galleryVisible.value) return false
  const idx = flatIndexMap.value.get(itemId)
  if (idx === undefined) return false
  return idx < mountedThumbBudget.value
}

function stopStaggerMount() {
  if (staggerTimer !== null) {
    window.clearInterval(staggerTimer)
    staggerTimer = null
  }
}

function startStaggerMount() {
  const total = flatItems.value.length
  if (!galleryVisible.value || total === 0) return
  if (mountedThumbBudget.value >= total) {
    stopStaggerMount()
    return
  }
  if (staggerTimer !== null) return
  staggerTimer = window.setInterval(() => {
    if (document.hidden) return
    mountedThumbBudget.value = Math.min(flatItems.value.length, mountedThumbBudget.value + 2)
    if (mountedThumbBudget.value >= flatItems.value.length) {
      stopStaggerMount()
    }
  }, 120)
}

watch(
  [galleryVisible, () => flatItems.value.length],
  ([visible, total]) => {
    if (visible && total > 0 && mountedThumbBudget.value < total) {
      startStaggerMount()
    }
  }
)

// ============================================================================
// 数据拉取、管理员手动触发与频率切换
// ============================================================================

function previewRenderURL(item: PelicanShowcaseItem): string | undefined {
  if (!item.render_url) return undefined
  return item.render_url.includes('?') ? `${item.render_url}&preview=1` : `${item.render_url}?preview=1`
}

function groupsSignature(groups: PelicanShowcaseListResponse['groups']): string {
  return (groups || [])
    .map((g) => `${g.model}:${(g.items || []).map((it) => `${it.id}@${it.render_url || ''}`).join(',')}`)
    .join('|')
}

async function loadShowcase(silent = false) {
  if (!silent) loading.value = true
  try {
    const res = await listPelicanShowcase({ per_model: 5, include_html: false, asAdmin: authStore.isAdmin })
    const unchanged =
      state.value.groups.length > 0 &&
      groupsSignature(state.value.groups) === groupsSignature(res.groups)
    if (unchanged) {
      state.value.interval_minutes = res.interval_minutes
      state.value.models = res.models
      state.value.next_model = res.next_model
      state.value.running = res.running
      state.value.running_model = res.running_model
      state.value.last_run_at = res.last_run_at
      state.value.last_model = res.last_model
      state.value.last_error = res.last_error
      state.value.total_count = res.total_count
    } else {
      state.value = res
    }
    if (res.running) {
      startFastPoll()
    } else {
      stopFastPoll()
    }
  } catch (err: unknown) {
    if (!silent) {
      appStore.showError(extractApiErrorMessage(err, t('pelicanShowcase.loadFailed')))
    }
  } finally {
    if (!silent) loading.value = false
  }
}

function startFastPoll() {
  if (fastPollTimer !== null) return
  fastPollTimer = window.setInterval(() => {
    if (!document.hidden) void loadShowcase(true)
  }, 10_000)
}

function stopFastPoll() {
  if (fastPollTimer !== null) {
    window.clearInterval(fastPollTimer)
    fastPollTimer = null
  }
}

async function handleTrigger() {
  if (triggering.value || state.value.running) return
  triggering.value = true
  try {
    const res = await triggerPelicanShowcase(selectedTriggerModel.value)
    if (res.already_running) {
      appStore.showInfo(t('pelicanShowcase.alreadyRunning', { model: res.running_model || t('pelicanShowcase.pleaseWait') }))
    } else {
      const target = res.model === 'all'
        ? t('pelicanShowcase.triggeredAll', { count: state.value.models.length })
        : (res.model || state.value.next_model)
      appStore.showSuccess(t('pelicanShowcase.triggerSuccess', { target }))
      state.value.running = true
      state.value.running_model = res.model || state.value.next_model
    }
    startFastPoll()
    window.setTimeout(() => void loadShowcase(true), 2000)
  } catch (err: unknown) {
    appStore.showError(extractApiErrorMessage(err, t('pelicanShowcase.triggerFailed')))
  } finally {
    triggering.value = false
  }
}

async function handleIntervalChange(event: Event) {
  const select = event.target as HTMLSelectElement
  const nextInterval = Number(select.value)
  const prevInterval = state.value.interval_minutes
  if (!Number.isFinite(nextInterval) || nextInterval === prevInterval) return
  savingInterval.value = true
  try {
    const res = await updatePelicanShowcaseSettings(nextInterval)
    state.value.interval_minutes = res.interval_minutes
    const opt = intervalOptions.find((o) => o.value === res.interval_minutes)
    const label = opt ? t(opt.labelKey) : `${res.interval_minutes}m`
    appStore.showSuccess(
      res.interval_minutes === 0
        ? t('pelicanShowcase.intervalPausedToast')
        : t('pelicanShowcase.intervalUpdatedToast', { label })
    )
  } catch (err: unknown) {
    select.value = String(prevInterval)
    appStore.showError(extractApiErrorMessage(err, t('pelicanShowcase.intervalUpdateFailed')))
  } finally {
    savingInterval.value = false
  }
}

async function ensureActiveHTML(): Promise<string> {
  const item = activeItem.value
  if (!item) return ''
  if (activeHTML.value) return activeHTML.value
  if (item.html) {
    activeHTML.value = item.html
    return item.html
  }
  const targetId = item.id
  modalLoading.value = true
  try {
    const res = await getPelicanShowcaseHTML(targetId, authStore.isAdmin)
    item.html = res.html
    if (activeItem.value?.id === targetId) {
      activeHTML.value = res.html
    }
    return res.html
  } catch (err: unknown) {
    if (activeItem.value?.id === targetId) {
      appStore.showError(extractApiErrorMessage(err, t('pelicanShowcase.loadHtmlFailed')))
    }
    return ''
  } finally {
    if (activeItem.value?.id === targetId) {
      modalLoading.value = false
    }
  }
}

async function openModal(item: PelicanShowcaseItem) {
  activeItem.value = item
  showSource.value = false
  activeHTML.value = item.html || ''
  modalLoading.value = false
  if (!item.render_url && !item.html) {
    await ensureActiveHTML()
  }
}

async function toggleSource() {
  if (!showSource.value) {
    showSource.value = true
    await ensureActiveHTML()
  } else {
    showSource.value = false
  }
}

function closeModal() {
  activeItem.value = null
  activeHTML.value = ''
  showSource.value = false
}

function stepActive(delta: number) {
  const nextIdx = activeFlatIndex.value + delta
  if (nextIdx < 0 || nextIdx >= flatItems.value.length) return
  void openModal(flatItems.value[nextIdx])
}

async function copyActiveHTML() {
  const html = await ensureActiveHTML()
  if (!html) return
  try {
    await navigator.clipboard.writeText(html)
    appStore.showSuccess(t('pelicanShowcase.copiedHtml'))
  } catch {
    appStore.showError(t('pelicanShowcase.copyFailed'))
  }
}

function formatSeconds(ms: number): string {
  if (!ms || ms <= 0) return '-'
  if (ms < 1000) return `${ms}ms`
  return `${(ms / 1000).toFixed(1)}s`
}

function formatRelativeTime(iso: string): string {
  if (!iso) return ''
  const ts = Date.parse(iso)
  if (Number.isNaN(ts)) return iso
  const diffSec = Math.max(0, Math.floor((nowTick.value - ts) / 1000))
  if (diffSec < 60) return t('pelicanShowcase.justNow')
  const diffMin = Math.floor(diffSec / 60)
  if (diffMin < 60) return t('pelicanShowcase.minutesAgo', { n: diffMin })
  const diffHour = Math.floor(diffMin / 60)
  if (diffHour < 24) return t('pelicanShowcase.hoursAgo', { n: diffHour })
  return t('pelicanShowcase.daysAgo', { n: Math.floor(diffHour / 24) })
}

function formatFullTime(iso: string): string {
  if (!iso) return ''
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return iso
  return d.toLocaleString(locale.value || 'zh-CN', { hour12: false })
}

function handleKeydown(e: KeyboardEvent) {
  if (!activeItem.value || e.altKey || e.ctrlKey || e.metaKey) return
  if (e.key === 'Escape') closeModal()
  else if (!showSource.value && e.key === 'ArrowLeft') stepActive(-1)
  else if (!showSource.value && e.key === 'ArrowRight') stepActive(1)
}

onMounted(() => {
  if (typeof IntersectionObserver !== 'undefined' && galleryRootRef.value) {
    galleryObserver = new IntersectionObserver(
      (entries) => {
        if (entries.some((entry) => entry.isIntersecting)) {
          galleryVisible.value = true
          startStaggerMount()
          galleryObserver?.disconnect()
          galleryObserver = null
        }
      },
      { rootMargin: '320px 0px' }
    )
    galleryObserver.observe(galleryRootRef.value)
  } else {
    galleryVisible.value = true
  }
  void loadShowcase(false)
  refreshTimer = window.setInterval(() => {
    if (!document.hidden) void loadShowcase(true)
  }, 60_000)
  tickTimer = window.setInterval(() => {
    if (!document.hidden) nowTick.value = Date.now()
  }, 30_000)
  window.addEventListener('keydown', handleKeydown)
})

onBeforeUnmount(() => {
  if (refreshTimer !== null) window.clearInterval(refreshTimer)
  if (tickTimer !== null) window.clearInterval(tickTimer)
  stopStaggerMount()
  stopFastPoll()
  galleryObserver?.disconnect()
  galleryObserver = null
  window.removeEventListener('keydown', handleKeydown)
})
</script>
