<template>
  <AppLayout>
    <div class="app-page-scroll mx-auto max-w-[1050px] space-y-5">
      <header>
        <h1 class="page-title text-2xl font-semibold text-gray-950 dark:text-white">路由设置</h1>
        <p class="mt-1 text-sm text-gray-500 dark:text-dark-400">为每个 API Key 选择主分组和同平台候选分组。</p>
      </header>
      <section class="card overflow-hidden">
        <div class="flex flex-col gap-3 border-b border-gray-100 p-5 sm:flex-row sm:items-center sm:justify-between dark:border-dark-700">
          <h2 class="text-lg font-semibold text-gray-900 dark:text-white">分组路由</h2>
          <div class="flex flex-wrap items-center gap-3">
            <span role="status" class="text-sm text-gray-600 dark:text-dark-300">{{ successMessage }}</span>
            <button class="btn btn-primary" type="button" :disabled="!canSave" @click="saveRouting">
              <Icon name="check" size="sm" /><span>{{ saving ? '保存中…' : '保存路由' }}</span>
            </button>
          </div>
        </div>
        <div class="space-y-5 p-5">
          <div v-if="loadError" class="space-y-2">
            <p role="alert" class="text-sm text-red-700 dark:text-red-300">{{ loadError }}</p>
            <button class="btn btn-secondary" type="button" :disabled="loading" @click="loadNextPage">重试</button>
          </div>
          <p v-if="loading && !keys.length" role="status" class="text-sm text-gray-500 dark:text-dark-400">正在加载路由设置…</p>
          <div v-else-if="!keys.length && !loadError" class="py-10 text-center">
            <p class="text-sm font-medium text-gray-700 dark:text-dark-200">当前账户没有 API Key</p>
            <p class="mt-1 text-xs text-gray-500 dark:text-dark-400">请先在 API 密钥页面创建 Key。</p>
          </div>
          <template v-if="selectedKey">
            <label class="block space-y-1.5">
              <span class="text-xs font-medium text-gray-600 dark:text-dark-300">API Key</span>
              <select id="route-key" v-model="selectedKeyId" class="input w-full py-2 text-sm">
                <option v-for="key in keys" :key="key.id" :value="key.id">{{ key.name || `Key #${key.id}` }}</option>
              </select>
            </label>
            <button v-if="page < pages && !loadError" class="btn btn-secondary" type="button" :disabled="loading" @click="loadNextPage">
              {{ loading ? '加载中…' : '加载更多 Key' }}
            </button>
            <label class="block space-y-1.5">
              <span class="text-xs font-medium text-gray-600 dark:text-dark-300">主分组</span>
              <select id="route-primary" v-model="draft.group_id" class="input w-full py-2 text-sm">
                <option :value="null" disabled>请选择主分组</option>
                <option v-if="draft.group_id !== null && !primary" :value="draft.group_id" disabled>分组 #{{ draft.group_id }}（不可用）</option>
                <option v-for="group in groups" :key="group.id" :value="group.id">{{ group.name }} · {{ group.platform }}</option>
              </select>
            </label>
            <div class="rounded-xl border border-gray-200 bg-gray-50/70 p-4 dark:border-dark-700 dark:bg-dark-900/40">
              <div class="flex items-center justify-between gap-3">
                <span id="route-mode" class="text-sm font-semibold text-gray-900 dark:text-white">自动路由</span>
                <button type="button" role="switch" aria-labelledby="route-mode" :aria-checked="draft.routing_mode === 'auto'"
                  :disabled="draft.routing_mode !== 'auto' && !candidates.length" class="relative h-6 w-11 shrink-0 rounded-full disabled:opacity-50"
                  :class="draft.routing_mode === 'auto' ? 'bg-primary-600' : 'bg-gray-400 dark:bg-dark-600'" @click="toggleMode">
                  <span class="absolute top-1 h-4 w-4 rounded-full bg-white shadow" :class="draft.routing_mode === 'auto' ? 'left-6' : 'left-1'" />
                </button>
              </div>
              <fieldset v-if="draft.routing_mode === 'auto' || invalidFallbacks.length" class="mt-3 space-y-2">
                <legend class="text-sm text-gray-600 dark:text-dark-300">候选分组</legend>
                <label v-for="group in candidates" v-show="draft.routing_mode === 'auto'" :key="group.id" class="flex cursor-pointer items-center gap-3 text-sm">
                  <input v-model="draft.auto_route_group_ids" type="checkbox" :value="group.id">{{ group.name }}
                </label>
                <label v-for="id in invalidFallbacks" :key="id" class="flex cursor-pointer items-center gap-3 text-sm">
                  <input v-model="draft.auto_route_group_ids" type="checkbox" :value="id">分组 #{{ id }}（不可用于当前路由，取消勾选以移除）
                </label>
              </fieldset>
              <p v-if="validation || !candidates.length" class="mt-2 text-sm text-gray-600 dark:text-dark-300">{{ validation || '当前主分组没有同平台候选分组。' }}</p>
            </div>
            <p v-if="saveError" role="alert" class="text-sm text-red-700 dark:text-red-300">{{ saveError }}</p>
          </template>
        </div>
      </section>
    </div>
  </AppLayout>
</template>

<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import AppLayout from '@/components/layout/AppLayout.vue'
import Icon from '@/components/icons/Icon.vue'
import { keysAPI } from '@/api/keys'
import { userGroupsAPI } from '@/api/groups'
import type { ApiKey, Group } from '@/types'
import { extractApiErrorMessage } from '@/utils/apiError'

type Route = Pick<ApiKey, 'group_id' | 'routing_mode' | 'auto_route_group_ids'>
type RouteKey = Pick<ApiKey, 'id' | 'name'> & Route
type RouteGroup = Pick<Group, 'id' | 'name' | 'platform'>

const keys = ref<RouteKey[]>([])
const groups = ref<RouteGroup[]>([])
const selectedKeyId = ref<number | null>(null)
const draft = ref<Route>({ group_id: null, routing_mode: 'fixed', auto_route_group_ids: [] })
const page = ref(0)
const pages = ref(1)
const loading = ref(false)
const saving = ref(false)
const loadError = ref('')
const saveError = ref('')
const successMessage = ref('')

const selectedKey = computed(() => keys.value.find(key => key.id === selectedKeyId.value))
const primary = computed(() => groups.value.find(group => group.id === draft.value.group_id))
const candidates = computed(() => {
  const group = primary.value
  return group ? groups.value.filter(candidate => candidate.platform === group.platform && candidate.id !== group.id) : []
})
const invalidFallbacks = computed(() => draft.value.auto_route_group_ids.filter(id =>
  draft.value.routing_mode !== 'auto' || !candidates.value.some(group => group.id === id)
))
const validation = computed(() => {
  if (!primary.value) return groups.value.length ? '请选择可用的主分组。' : '当前账户没有可用分组。'
  if (invalidFallbacks.value.length) return '请移除不可用的候选分组，或更换主分组。'
  if (draft.value.routing_mode === 'auto' && !draft.value.auto_route_group_ids.length) return '自动路由至少需要一个同平台候选分组。'
  return ''
})
const canSave = computed(() => !saving.value && !!selectedKey.value && !validation.value && !sameRoute(draft.value, selectedKey.value))

function sameRoute(a: Route, b: Route) {
  return a.group_id === b.group_id && a.routing_mode === b.routing_mode &&
    a.auto_route_group_ids.length === b.auto_route_group_ids.length &&
    a.auto_route_group_ids.every((id, i) => id === b.auto_route_group_ids[i])
}

function copyRoute({ group_id, routing_mode, auto_route_group_ids }: Route): Route {
  return { group_id, routing_mode: routing_mode || 'fixed', auto_route_group_ids: [...(auto_route_group_ids ?? [])] }
}

function summarize(key: ApiKey): RouteKey {
  return { id: key.id, name: key.name, ...copyRoute(key) }
}

function toggleMode() {
  const mode = draft.value.routing_mode === 'auto' ? 'fixed' : 'auto'
  draft.value.routing_mode = mode
  if (mode === 'fixed') draft.value.auto_route_group_ids = []
}

async function loadNextPage() {
  if (loading.value || page.value >= pages.value) return
  loading.value = true
  loadError.value = ''
  try {
    const next = page.value + 1
    const { items, pages: totalPages } = await keysAPI.list(next, 20)
    const summaries = items.map(summarize)
    if (next === 1 && summaries.length) {
      groups.value = (await userGroupsAPI.getAvailable()).filter(group => group.status !== 'inactive')
        .map(({ id, name, platform }) => ({ id, name, platform }))
    }
    keys.value.push(...summaries)
    pages.value = totalPages
    page.value = next
    if (next === 1) selectedKeyId.value = summaries[0]?.id ?? null
  } catch (error) {
    loadError.value = extractApiErrorMessage(error, '路由设置加载失败')
  } finally {
    loading.value = false
  }
}

watch(selectedKeyId, () => {
  if (selectedKey.value) draft.value = copyRoute(selectedKey.value)
}, { flush: 'sync' })

watch(draft, () => {
  successMessage.value = ''
  saveError.value = ''
}, { deep: true, flush: 'sync' })

async function saveRouting() {
  const key = selectedKey.value
  if (!key || !canSave.value) return
  const editor = draft.value
  const submitted = copyRoute(editor)
  saving.value = true
  saveError.value = ''
  successMessage.value = ''
  try {
    const updated = summarize(await keysAPI.update(key.id, submitted))
    const idx = keys.value.findIndex(item => item.id === key.id)
    if (idx >= 0) keys.value[idx] = updated
    if (draft.value !== editor || !sameRoute(editor, submitted)) return
    if (sameRoute(updated, submitted)) successMessage.value = '路由已保存'
    else saveError.value = '保存结果与所选路由不一致，请检查后重试。'
  } catch (error) {
    if (draft.value === editor && sameRoute(editor, submitted)) {
      saveError.value = extractApiErrorMessage(error, '路由保存失败，请重试。')
    }
  } finally {
    saving.value = false
  }
}

onMounted(loadNextPage)
</script>
