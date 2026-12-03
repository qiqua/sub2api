import { computed, onBeforeUnmount, shallowRef, watch, type Ref } from 'vue'
import type { Column } from '@/components/common/types'

const validSize = (value: unknown): value is number =>
  typeof value === 'number' && Number.isFinite(value) && value > 0
const pixels = (value: unknown, fallback: number) => validSize(value) ? Math.max(1, Math.round(value)) : fallback
const minimum = (col: Column) => pixels(col.minWidth, 64)
const maximum = (col: Column) => Math.max(minimum(col), pixels(col.maxWidth, 960))
const bound = (col: Column, width: number) => Math.max(minimum(col), Math.min(maximum(col), Math.round(width)))

function readWidths(key?: string): Map<string, number> {
  const result = new Map<string, number>()
  if (!key) return result
  try {
    const raw = localStorage.getItem(key)
    if (!raw) return result
    const stored = JSON.parse(raw)
    if (stored?.version !== 1 || !stored.widths || typeof stored.widths !== 'object' || Array.isArray(stored.widths)) return result
    for (const [column, value] of Object.entries(stored.widths)) {
      if (validSize(value)) result.set(column, value)
    }
  } catch { /* Preferences are optional in restricted browsing contexts. */ }
  return result
}

export function useColumnWidths(
  columns: () => Column[],
  storageKey: () => string | undefined,
  enabled: Ref<boolean>
) {
  const saved = shallowRef(new Map<string, number>())
  const preview = shallowRef<{ key: string; width: number } | null>(null)
  let drag: { column: Column; pointer: number; handle: HTMLElement; x: number; width: number } | null = null

  const defaultWidth = (col: Column) => bound(col, pixels(col.width, 160))
  const widthOf = (col: Column) => {
    if (col.resizable === false) return defaultWidth(col)
    if (preview.value?.key === col.key) return preview.value.width
    return bound(col, saved.value.get(col.key) ?? defaultWidth(col))
  }

  function save(col: Column, width: number) {
    const next = new Map(saved.value)
    if (width === defaultWidth(col)) next.delete(col.key)
    else next.set(col.key, width)
    saved.value = next
    const key = storageKey()
    if (!key) return
    try {
      localStorage.setItem(key, JSON.stringify({ version: 1, widths: Object.fromEntries(next) }))
    } catch { /* Keep the in-memory preference when storage is unavailable. */ }
  }

  function cancel() {
    if (!drag) return
    const { pointer, handle } = drag
    drag = null
    preview.value = null
    window.removeEventListener('pointermove', move)
    window.removeEventListener('pointerup', finish)
    window.removeEventListener('pointercancel', pointerCancelled)
    window.removeEventListener('keydown', escape, true)
    window.removeEventListener('blur', cancel)
    handle.removeEventListener('lostpointercapture', pointerCancelled)
    handle.removeEventListener('blur', cancel)
    if (handle.hasPointerCapture?.(pointer)) handle.releasePointerCapture(pointer)
  }

  function pointerCancelled(event: PointerEvent) {
    if (event.pointerId === drag?.pointer) cancel()
  }
  function escape(event: KeyboardEvent) {
    if (event.key !== 'Escape') return
    event.preventDefault()
    event.stopPropagation()
    cancel()
  }
  function move(event: PointerEvent) {
    if (!drag || event.pointerId !== drag.pointer || !Number.isFinite(event.clientX)) return
    preview.value = { key: drag.column.key, width: bound(drag.column, drag.width + event.clientX - drag.x) }
  }
  function finish(event: PointerEvent) {
    if (!drag || event.pointerId !== drag.pointer) return
    move(event)
    const width = preview.value?.width
    if (width !== undefined && width !== drag.width) save(drag.column, width)
    cancel()
  }

  function start(event: PointerEvent, column: Column) {
    if (drag || event.button !== 0 || event.isPrimary === false || !Number.isFinite(event.clientX)) return
    const handle = event.currentTarget as HTMLElement
    const width = widthOf(column)
    handle.focus({ preventScroll: true })
    drag = { column, handle, pointer: event.pointerId, x: event.clientX, width }
    preview.value = { key: column.key, width }
    // Window tracking also handles browsers that cannot capture this pointer.
    try { handle.setPointerCapture?.(event.pointerId) } catch { /* inactive pointer */ }
    handle.addEventListener('lostpointercapture', pointerCancelled)
    handle.addEventListener('blur', cancel)
    window.addEventListener('pointermove', move)
    window.addEventListener('pointerup', finish)
    window.addEventListener('pointercancel', pointerCancelled)
    window.addEventListener('keydown', escape, true)
    window.addEventListener('blur', cancel)
  }

  function keyboard(event: KeyboardEvent, col: Column) {
    if (drag || event.altKey || event.ctrlKey || event.metaKey) return
    const step = event.shiftKey ? 24 : 8
    let width: number
    switch (event.key) {
      case 'ArrowLeft': width = widthOf(col) - step; break
      case 'ArrowRight': width = widthOf(col) + step; break
      case 'Home': width = minimum(col); break
      case 'End': width = maximum(col); break
      case 'Enter': width = defaultWidth(col); break
      default: return
    }
    event.preventDefault()
    event.stopPropagation()
    save(col, bound(col, width))
  }

  watch(storageKey, key => {
    cancel()
    saved.value = readWidths(key)
  }, { immediate: true, flush: 'sync' })
  watch([enabled, columns], cancel, { deep: true, flush: 'sync' })
  onBeforeUnmount(cancel)

  return {
    widthOf, minimum, maximum, start, keyboard,
    dragging: computed(() => preview.value !== null),
    reset: (col: Column) => save(col, defaultWidth(col))
  }
}
