/**
 * [INPUT]: 依赖 vitest、vue ref/nextTick、../publicTransitFormat 与 @/composables/useLazyModalMount
 * [OUTPUT]: 验证公开披露页多平台显示名映射与通用懒挂载函数粘性首次激活契约
 * [POS]: views/public/__tests__ 单元测试套件
 * [PROTOCOL]: Update this header on change, then check GEMINI.md
 */
import { describe, expect, it } from 'vitest'
import { ref } from 'vue'
import { useLazyModalMount } from '@/composables/useLazyModalMount'
import { formatMultiplier, formatTokenPrice, platformLabel } from '../publicTransitFormat'

describe('publicTransitFormat & useLazyModalMount', () => {
  it('maps domestic, hosted, and native System One platforms to readable display labels', () => {
    expect(platformLabel('deepseek')).toBe('DeepSeek')
    expect(platformLabel('zhipu')).toBe('Zhipu GLM')
    expect(platformLabel('ollama_cloud')).toBe('Ollama Cloud')
    expect(platformLabel('opencode_go')).toBe('OpenCode Go')
    expect(platformLabel('typesafe')).toBe('TypeSafe')
    expect(platformLabel('composite')).toBe('Composite')
    expect(formatMultiplier(0.75)).toBe('0.75x')
    expect(formatTokenPrice(1.5e-7)).toBe('$0.15')
  })

  it('keeps modal unmounted initially and sticky-mounted once opened', () => {
    const visible = ref(false)
    const mounted = useLazyModalMount(visible)
    expect(mounted.value).toBe(false)

    visible.value = true
    expect(mounted.value).toBe(true)

    visible.value = false
    expect(mounted.value).toBe(true)
  })
})
