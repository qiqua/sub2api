/**
 * [INPUT]: 依赖 vue 的 ref/onMounted/onUnmounted
 * [OUTPUT]: 导出 useChatDragAndLightbox 组合式函数，封装嵌套拖拽深度计数防抖与大图灯箱 ESC 退出
 * [POS]: views/user/chat 的交互状态辅助模块，为 ChatView 剥离 DOM 拖拽与键盘事件样板代码
 * [PROTOCOL]: Update this header on change, then check GEMINI.md
 */
import { onMounted, onUnmounted, ref } from 'vue'
import { saveAs } from 'file-saver'
import type { ChatMode, ChatSession, GeneratedImageItem } from './types'

export function makeChatId(prefix = 'id'): string {
  return `${prefix}_${Date.now()}_${Math.random().toString(36).slice(2, 8)}`
}

export function buildNewChatSession(
  title: string,
  mode: ChatMode,
  keyId: number | null
): ChatSession {
  return {
    id: makeChatId('sess'),
    title,
    mode,
    keyId,
    model: '',
    systemPrompt: '',
    pinned: false,
    messages: [],
    updatedAt: Date.now()
  }
}

export async function exportChatSessionAsMarkdown(session: ChatSession): Promise<void> {
  const { sessionToMarkdown } = await import('./fileParser')
  const md = sessionToMarkdown(session)
  const blob = new Blob([md], { type: 'text/markdown;charset=utf-8' })
  saveAs(blob, `${(session.title || 'chat').slice(0, 40)}.md`)
}

export function useChatDragAndLightbox(onFilesDropped: (files: File[]) => void) {
  const draggingFiles = ref(false)
  const lightboxImage = ref<GeneratedImageItem | null>(null)
  let dragDepth = 0

  function hasDraggedFiles(e: DragEvent): boolean {
    const types = e.dataTransfer?.types
    return Boolean(types && Array.from(types).includes('Files'))
  }

  function onDragEnter(e: DragEvent) {
    if (!hasDraggedFiles(e)) return
    dragDepth++
    draggingFiles.value = true
  }

  function onDragOver(e: DragEvent) {
    if (!hasDraggedFiles(e)) return
    draggingFiles.value = true
  }

  function onDragLeave(e: DragEvent) {
    if (!hasDraggedFiles(e) && dragDepth === 0) return
    dragDepth = Math.max(0, dragDepth - 1)
    if (dragDepth === 0) {
      draggingFiles.value = false
    }
  }

  function onDrop(e: DragEvent) {
    dragDepth = 0
    draggingFiles.value = false
    const files = e.dataTransfer?.files ? Array.from(e.dataTransfer.files) : []
    if (files.length > 0) {
      onFilesDropped(files)
    }
  }

  function handleKeydown(e: KeyboardEvent) {
    if (e.key === 'Escape' && lightboxImage.value) {
      lightboxImage.value = null
    }
  }

  onMounted(() => {
    window.addEventListener('keydown', handleKeydown)
  })

  onUnmounted(() => {
    window.removeEventListener('keydown', handleKeydown)
  })

  return {
    draggingFiles,
    lightboxImage,
    onDragEnter,
    onDragOver,
    onDragLeave,
    onDrop
  }
}
