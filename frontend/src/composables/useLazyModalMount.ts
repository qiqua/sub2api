/**
 * [INPUT]: depends on Vue ref, watch, and Ref<boolean>
 * [OUTPUT]: exports useLazyModalMount composable for sticky first-open modal/panel mounting
 * [POS]: shared composable in src/composables preventing initial bundle/DOM mount of closed dialogs
 * [PROTOCOL]: Update this header on change, then check GEMINI.md
 */
import { ref, watch, type Ref } from 'vue'

export function useLazyModalMount(visible: Ref<boolean>): Ref<boolean> {
  const mounted = ref(visible.value)
  watch(
    visible,
    (isOpen) => {
      if (isOpen) {
        mounted.value = true
      }
    },
    { flush: 'sync' }
  )
  return mounted
}
