import { inject, onScopeDispose, provide, ref, type InjectionKey, type Ref } from 'vue'

type FilterPopover = { anchor: Ref<HTMLElement | null>; close: () => void }
const filterPopovers: InjectionKey<Set<FilterPopover>> = Symbol('filterPopovers')

/** Only popovers anchored inside the panel belong to the disclosure. */
export function useFilterDisclosure(beforeCollapse?: () => void) {
  const expanded = ref(true)
  const triggerRef = ref<HTMLButtonElement | null>(null)
  const panelRef = ref<HTMLElement | null>(null)
  const popovers = new Set<FilterPopover>()
  provide(filterPopovers, popovers)

  function toggleFilters() {
    if (expanded.value) {
      // Focus first: a field may own a focused listbox teleported outside the panel.
      triggerRef.value?.focus({ preventScroll: true })
      for (const popover of popovers) {
        if (panelRef.value?.contains(popover.anchor.value)) popover.close()
      }
      beforeCollapse?.()
    }
    expanded.value = !expanded.value
  }
  return { expanded, triggerRef, panelRef, toggleFilters }
}

export function useFilterPopover(anchor: Ref<HTMLElement | null>, close: () => void) {
  const popovers = inject(filterPopovers, null)
  if (!popovers) return
  const popover = { anchor, close }
  popovers.add(popover)
  onScopeDispose(() => popovers.delete(popover))
}
