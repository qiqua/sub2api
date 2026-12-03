import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import LeaderboardView from '../LeaderboardView.vue'
import type { UsageLeaderboardResponse } from '@/api/usage'
import en from '@/i18n/locales/en/consoleReplica'

const { get } = vi.hoisted(() => ({ get: vi.fn() }))
vi.mock('@/api/client', () => ({ apiClient: { get } }))
vi.mock('@/components/layout/AppLayout.vue', () => ({ default: { template: '<main><slot /></main>' } }))

function result(overrides: Partial<UsageLeaderboardResponse> = {}): UsageLeaderboardResponse {
  return {
    items: [{ name: '', actual_cost: 1.25, requests: 3, tokens: 321 }],
    total_actual_cost: 6.125, total_requests: 8, total_tokens: 901, total_items: 4, my_rank: 1,
    start_date: '2025-04-10', end_date: '2025-04-10', ...overrides,
  }
}

function render() {
  return mount(LeaderboardView, { global: {
    stubs: { Icon: true },
    plugins: [createI18n({ legacy: false, locale: 'en', messages: { en: { ...en, common: { refresh: 'Refresh' } } } })],
  } })
}
let wrapper: VueWrapper
beforeEach(() => { get.mockReset() })
afterEach(() => { wrapper?.unmount() })

describe('usage leaderboard', () => {
  it('shows returned spend, full-range totals and the viewer’s rank; refresh fetches again', async () => {
    get.mockResolvedValueOnce({ data: result() }).mockResolvedValueOnce({ data: result({ total_actual_cost: 14.5, my_rank: 12 }) })
    wrapper = render()
    await flushPromises()
    expect(wrapper.get('tbody').text()).toContain('Me')
    expect(wrapper.get('tbody').text()).toContain('$1.250000')
    expect(wrapper.get('dl').text()).toContain('$6.125000')
    await wrapper.findAll('button').find(b => b.text() === 'Refresh')!.trigger('click')
    await flushPromises()
    expect(wrapper.get('dl').text()).toContain('$14.500000')
    expect(wrapper.get('dl').text()).toContain('12')
    expect(wrapper.get('tbody').text()).toContain('Anonymous user')
  })

  it('switches period and dimension without displaying an older response or guessed totals', async () => {
    const pending = Promise.withResolvers<{ data: UsageLeaderboardResponse }>()
    get.mockReturnValueOnce(pending.promise)
    get.mockResolvedValue({ data: result({ my_rank: null, items: [{ name: 'studio-key', actual_cost: 2.5, requests: 7, tokens: 55 }] }) })
    wrapper = render()
    expect(wrapper.find('dl').exists()).toBe(false)
    await wrapper.get('select').setValue('week')
    await wrapper.findAll('button').find(b => b.text() === 'My API keys')!.trigger('click')
    await flushPromises()
    expect(get).toHaveBeenLastCalledWith('/usage/leaderboard', expect.objectContaining({ params: { dimension: 'api_keys', period: 'week', limit: 10 } }))
    pending.resolve({ data: result() })
    await flushPromises()
    expect(wrapper.get('tbody').text()).toContain('studio-key')
    expect(wrapper.get('dl').text()).not.toContain('My rank')
  })

  it('shows a load error when the backend does not serve rankings', async () => {
    get.mockResolvedValueOnce({ data: {} })
    wrapper = render()
    await flushPromises()
    expect(wrapper.get('[role="alert"]').text()).toContain('Could not load rankings')
    expect(wrapper.find('dl').exists()).toBe(false)
  })

  it('distinguishes a denied ranking from a successful empty result', async () => {
    get.mockRejectedValueOnce({ message: 'User ranking is hidden' }).mockResolvedValueOnce({ data: result({ items: [], my_rank: null, total_actual_cost: 0, total_requests: 0, total_tokens: 0, total_items: 0 }) })
    wrapper = render()
    await flushPromises()
    expect(wrapper.get('[role="alert"]').text()).toContain('User ranking is hidden')
    expect(wrapper.find('dl').exists()).toBe(false)
    expect(wrapper.text()).not.toContain('No usage recorded')
    await wrapper.findAll('button').find(b => b.text() === 'My models')!.trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('No usage recorded')
    expect(wrapper.get('dl').text()).toContain('$0.000000')
  })
})
