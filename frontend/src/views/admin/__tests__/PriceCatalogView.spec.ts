/**
 * [INPUT]: 依赖 vitest、@vue/test-utils、vue-i18n 与 PriceCatalogView 组件
 * [OUTPUT]: 验证多源分歧核价选择（参考源单选 + 主源单选 + 未选跳过）与乐观并发提交参数契约
 * [POS]: views/admin/__tests__ 的管理端视图单元测试套件
 * [PROTOCOL]: Update this header on change, then check GEMINI.md
 */
import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import en from '@/i18n/locales/en/priceCatalog'
import { describe, expect, it, vi } from 'vitest'
import PriceCatalogView from '../PriceCatalogView.vue'

const api = vi.hoisted(() => ({ get: vi.fn(), apply: vi.fn() }))
vi.mock('@/api/admin/priceCatalog', () => ({ priceCatalogAPI: api }))
vi.mock('@/components/layout/AppLayout.vue', () => ({ default: { template: '<div><slot /></div>' } }))

describe('PriceCatalogView', () => {
  it('can save one disputed reference price and a sole primary quote while leaving other rows untouched', async () => {
    const primary = {
      source: 'synced',
      litellm_provider: 'demo',
      input_cost_per_token: 1e-6,
      output_cost_per_token: 2e-6,
      cache_read_input_token_cost: 0,
      cache_creation_input_token_cost: 0
    }
    const referenceURL = 'https://models.dev/api.json'
    const rows = ['a', 'b', 'c'].map((model, i) => ({
      model,
      kind: 'added',
      before: null,
      after: primary,
      conflict: false,
      verification: i === 0 ? 'different' : 'unverified',
      evidence:
        i === 0
          ? [{ url: referenceURL, status: 'different', price: { ...primary, output_cost_per_token: 3e-6 } }]
          : []
    }))
    api.get.mockResolvedValue({
      managed: true,
      status: {
        revision: 7,
        url: 'https://example.org/prices.json',
        hash: 'old',
        pending_hash: 'snapshot',
        minutes: 60,
        result: ''
      },
      rows: [],
      changes: rows,
      reference_sources: []
    })
    api.apply.mockResolvedValue({ saved: true })
    const wrapper = mount(PriceCatalogView, {
      global: {
        plugins: [createI18n({ legacy: false, locale: 'en', messages: { en: { priceCatalog: en } } })],
        stubs: { AppLayout: { template: '<div><slot /></div>' }, BaseDialog: true }
      }
    })
    await flushPromises()
    await wrapper.get('[data-testid="diff-tab"]').trigger('click')
    const button = wrapper.get('[data-testid="apply-prices"]')
    expect(button.attributes('disabled')).toBeDefined()
    await wrapper.get('[data-model="a"] select').setValue(referenceURL)
    await wrapper.get('[data-model="b"] select').setValue('primary')
    expect(button.attributes('disabled')).toBeUndefined()
    await button.trigger('click')
    await flushPromises()
    expect(api.apply).toHaveBeenCalledWith(7, 'snapshot', { a: referenceURL, b: 'primary' })
    wrapper.unmount()
  })

  it('filters pending diff rows by search query and extracts backend error messages on conflict', async () => {
    const primary = {
      source: 'synced',
      litellm_provider: 'openai',
      input_cost_per_token: 1e-6,
      output_cost_per_token: 2e-6,
      cache_read_input_token_cost: 0,
      cache_creation_input_token_cost: 0
    }
    api.get.mockResolvedValue({
      managed: true,
      status: {
        revision: 8,
        url: 'https://example.org/prices.json',
        hash: 'old',
        pending_hash: 'snap2',
        minutes: 60,
        result: ''
      },
      rows: [],
      changes: [
        { model: 'deepseek-flash', kind: 'added', before: null, after: primary, conflict: false, verification: 'matched', evidence: [] },
        { model: 'claude-opus-4-6', kind: 'changed', before: primary, after: primary, conflict: false, verification: 'different', evidence: [{ url: 'https://basellm.github.io/llm-metadata/api/newapi/ratio_config-v1-base.json', status: 'different', price: primary }] }
      ],
      reference_sources: []
    })
    api.apply.mockRejectedValueOnce({
      response: { data: { message: 'The price catalog changed. Refresh and review the latest revision.' } }
    })

    const wrapper = mount(PriceCatalogView, {
      global: {
        plugins: [createI18n({ legacy: false, locale: 'en', messages: { en: { priceCatalog: en } } })],
        stubs: { AppLayout: { template: '<div><slot /></div>' }, BaseDialog: true }
      }
    })
    await flushPromises()
    await wrapper.get('[data-testid="diff-tab"]').trigger('click')

    const searchInput = wrapper.get('input[type="search"]')
    await searchInput.setValue('claude')
    expect(wrapper.findAll('article')).toHaveLength(1)
    expect(wrapper.text()).toContain('BaseLLM')

    await wrapper.get('[data-model="claude-opus-4-6"] select').setValue('primary')
    await wrapper.get('[data-testid="apply-prices"]').trigger('click')
    await flushPromises()
    expect(wrapper.get('[role="alert"]').text()).toContain('The price catalog changed.')
    wrapper.unmount()
  })
})
