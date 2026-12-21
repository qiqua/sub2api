<template>
  <!-- 桌面固定侧栏 -->
  <aside
    class="hidden w-64 shrink-0 flex-col border-r border-gray-200 bg-gray-50/70 dark:border-dark-700 dark:bg-dark-900/70 md:flex"
  >
    <div class="flex h-full flex-col">
      <!-- 新建会话与搜索 -->
      <div class="space-y-2 border-b border-gray-200/80 p-3 dark:border-dark-700/80">
        <button
          type="button"
          class="flex w-full items-center justify-center gap-2 rounded-xl bg-primary-600 px-3.5 py-2 text-sm font-medium text-white shadow-sm transition hover:bg-primary-500"
          @click="emit('create')"
        >
          <Icon name="plus" size="sm" />
          {{ t('chatStudio.sidebar.newChat') }}
        </button>

        <div class="relative">
          <Icon
            name="search"
            size="xs"
            class="pointer-events-none absolute left-2.5 top-1/2 -translate-y-1/2 text-gray-400 dark:text-dark-400"
          />
          <input
            v-model="searchQuery"
            type="text"
            :placeholder="t('chatStudio.sidebar.searchPlaceholder')"
            class="w-full rounded-lg border border-gray-200 bg-white py-1.5 pl-8 pr-7 text-xs text-gray-800 placeholder-gray-400 focus:border-primary-500 focus:outline-none dark:border-dark-700 dark:bg-dark-800 dark:text-dark-100 dark:placeholder-dark-400"
          />
          <button
            v-if="searchQuery"
            type="button"
            class="absolute right-2 top-1/2 -translate-y-1/2 text-gray-400 hover:text-gray-600 dark:hover:text-dark-200"
            @click="searchQuery = ''"
          >
            <Icon name="x" size="xs" />
          </button>
        </div>
      </div>

      <!-- 会话列表 -->
      <div class="min-h-0 flex-1 overflow-y-auto p-2">
        <div
          v-if="filteredSessions.length === 0"
          class="px-3 py-8 text-center text-xs text-gray-400 dark:text-dark-400"
        >
          {{ t('chatStudio.sidebar.empty') }}
        </div>

        <div class="space-y-1">
          <div
            v-for="item in filteredSessions"
            :key="item.id"
            class="group relative flex cursor-pointer items-start gap-2 rounded-xl px-2.5 py-2 text-left transition"
            :class="
              item.id === activeId
                ? 'bg-primary-500/10 text-primary-700 dark:bg-primary-500/15 dark:text-primary-300'
                : 'text-gray-700 hover:bg-gray-200/60 dark:text-dark-200 dark:hover:bg-dark-800'
            "
            @click="emit('select', item.id)"
            @dblclick.stop="startRename(item)"
          >
            <div class="min-w-0 flex-1">
              <div v-if="renamingId === item.id" class="flex items-center gap-1" @click.stop>
                <input
                  v-model="renameDraft"
                  type="text"
                  class="w-full rounded border border-primary-500 bg-white px-1.5 py-0.5 text-xs text-gray-900 focus:outline-none dark:bg-dark-800 dark:text-white"
                  @keydown.enter.prevent="commitRename(item.id)"
                  @keydown.esc.prevent="cancelRename"
                  @blur="commitRename(item.id)"
                />
              </div>
              <template v-else>
                <div class="flex items-center gap-1.5">
                  <span v-if="item.pinned" class="text-[11px] text-amber-500" :title="t('chatStudio.sidebar.pinned')">★</span>
                  <span class="truncate text-xs font-medium">
                    {{ item.title || t('chatStudio.sidebar.untitled') }}
                  </span>
                </div>
                <div class="mt-1 flex items-center gap-1.5 text-[11px] text-gray-400 dark:text-dark-400">
                  <span
                    class="rounded px-1 py-0.2 font-medium"
                    :class="modeBadgeClass(item.mode)"
                  >
                    {{ modeLabel(item.mode) }}
                  </span>
                  <span>·</span>
                  <span>{{ item.messages.length }} {{ t('chatStudio.sidebar.messagesUnit') }}</span>
                </div>
              </template>
            </div>

            <!-- 悬停操作按钮 -->
            <div
              v-if="renamingId !== item.id"
              class="hidden shrink-0 items-center gap-0.5 group-hover:flex"
              @click.stop
            >
              <button
                type="button"
                class="rounded p-1 text-gray-400 hover:bg-gray-200 hover:text-amber-500 dark:hover:bg-dark-700"
                :title="item.pinned ? t('chatStudio.sidebar.unpin') : t('chatStudio.sidebar.pin')"
                @click="emit('togglePin', item.id)"
              >
                <span class="text-xs leading-none">{{ item.pinned ? '★' : '☆' }}</span>
              </button>
              <button
                type="button"
                class="rounded p-1 text-gray-400 hover:bg-gray-200 hover:text-gray-700 dark:hover:bg-dark-700 dark:hover:text-white"
                :title="t('common.edit')"
                @click="startRename(item)"
              >
                <Icon name="edit" size="xs" />
              </button>
              <button
                type="button"
                class="rounded p-1 text-gray-400 hover:bg-red-50 hover:text-red-600 dark:hover:bg-red-900/30 dark:hover:text-red-400"
                :title="t('common.delete')"
                @click="emit('delete', item.id)"
              >
                <Icon name="trash" size="xs" />
              </button>
            </div>
          </div>
        </div>
      </div>

      <!-- 底部隐私提示 -->
      <div class="border-t border-gray-200/80 px-3 py-2 text-[11px] text-gray-400 dark:border-dark-700/80 dark:text-dark-400">
        {{ t('chatStudio.sidebar.localPrivacyNote') }}
      </div>
    </div>
  </aside>

  <!-- 移动端抽屉 -->
  <Teleport to="body">
    <div
      v-if="mobileOpen"
      class="fixed inset-0 z-50 flex md:hidden"
    >
      <div class="fixed inset-0 bg-black/50 backdrop-blur-xs" @click="emit('closeMobile')" />
      <div class="relative z-10 flex h-full w-72 max-w-[82vw] flex-col bg-white shadow-2xl dark:bg-dark-900">
        <div class="flex items-center justify-between border-b border-gray-200 px-3.5 py-3 dark:border-dark-700">
          <span class="text-sm font-semibold text-gray-900 dark:text-white">
            {{ t('chatStudio.sidebar.historyTitle') }}
          </span>
          <button
            type="button"
            class="rounded-lg p-1 text-gray-500 hover:bg-gray-100 dark:text-dark-300 dark:hover:bg-dark-800"
            @click="emit('closeMobile')"
          >
            <Icon name="x" size="sm" />
          </button>
        </div>

        <div class="p-3">
          <button
            type="button"
            class="flex w-full items-center justify-center gap-2 rounded-xl bg-primary-600 px-3.5 py-2 text-sm font-medium text-white"
            @click="handleMobileCreate"
          >
            <Icon name="plus" size="sm" />
            {{ t('chatStudio.sidebar.newChat') }}
          </button>
        </div>

        <div class="min-h-0 flex-1 space-y-1 overflow-y-auto px-2 pb-3">
          <div
            v-for="item in filteredSessions"
            :key="item.id"
            class="flex items-center justify-between gap-2 rounded-xl px-3 py-2.5 text-xs"
            :class="
              item.id === activeId
                ? 'bg-primary-500/10 font-semibold text-primary-700 dark:bg-primary-500/15 dark:text-primary-300'
                : 'text-gray-700 hover:bg-gray-100 dark:text-dark-200 dark:hover:bg-dark-800'
            "
            @click="handleMobileSelect(item.id)"
          >
            <span class="truncate">{{ item.title || t('chatStudio.sidebar.untitled') }}</span>
            <button
              type="button"
              class="shrink-0 rounded p-1 text-gray-400 hover:text-red-500"
              @click.stop="emit('delete', item.id)"
            >
              <Icon name="trash" size="xs" />
            </button>
          </div>
        </div>
      </div>
    </div>
  </Teleport>
</template>

<script setup lang="ts">
/**
 * [INPUT]: 接收会话列表 sessions、当前激活会话 activeId 与移动端开关 mobileOpen
 * [OUTPUT]: 渲染桌面固定侧栏与移动抽屉，派发 select/create/delete/rename/togglePin/closeMobile 事件
 * [POS]: views/user/chat 的多会话历史导航组件，支持本地搜索、置顶与双击重命名
 * [PROTOCOL]: Update this header on change, then check GEMINI.md
 */
import { computed, ref } from 'vue'
import { useI18n } from 'vue-i18n'
import Icon from '@/components/icons/Icon.vue'
import type { ChatMode, ChatSession } from './types'

const props = defineProps<{
  sessions: ChatSession[]
  activeId: string
  mobileOpen: boolean
}>()

const emit = defineEmits<{
  select: [id: string]
  create: []
  delete: [id: string]
  rename: [id: string, title: string]
  togglePin: [id: string]
  closeMobile: []
}>()

const { t } = useI18n()
const searchQuery = ref('')
const renamingId = ref<string | null>(null)
const renameDraft = ref('')

const filteredSessions = computed(() => {
  const q = searchQuery.value.trim().toLowerCase()
  if (!q) return props.sessions
  return props.sessions.filter((s) => {
    if (s.title?.toLowerCase().includes(q)) return true
    return s.messages.some((m) => m.content?.toLowerCase().includes(q))
  })
})

function modeLabel(mode: ChatMode): string {
  if (mode === 'image') return t('chatStudio.modes.image')
  if (mode === 'ppt') return t('chatStudio.modes.ppt')
  return t('chatStudio.modes.chat')
}

function modeBadgeClass(mode: ChatMode): string {
  if (mode === 'image') {
    return 'bg-purple-500/10 text-purple-600 dark:text-purple-400'
  }
  if (mode === 'ppt') {
    return 'bg-amber-500/10 text-amber-600 dark:text-amber-400'
  }
  return 'bg-blue-500/10 text-blue-600 dark:text-blue-400'
}

function startRename(session: ChatSession) {
  renamingId.value = session.id
  renameDraft.value = session.title || ''
}

function commitRename(id: string) {
  if (renamingId.value !== id) return
  const trimmed = renameDraft.value.trim()
  renamingId.value = null
  if (trimmed) {
    emit('rename', id, trimmed)
  }
}

function cancelRename() {
  renamingId.value = null
}

function handleMobileCreate() {
  emit('create')
  emit('closeMobile')
}

function handleMobileSelect(id: string) {
  emit('select', id)
  emit('closeMobile')
}
</script>
