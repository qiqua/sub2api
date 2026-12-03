import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import en from '@/i18n/locales/en'
import zh from '@/i18n/locales/zh'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import OAuth429ReviewView from '../OAuth429ReviewView.vue'
import type { OAuth429Config, OAuth429HistoryItem } from '@/api/admin/oauth429'

const client = vi.hoisted(() => ({ get: vi.fn(), put: vi.fn() }))
vi.mock('@/api/client', () => ({ apiClient: client }))
vi.mock('@/components/layout/AppLayout.vue', () => ({ default: { template: '<main><slot /></main>' } }))
enableAutoUnmount(afterEach)

const configURL = '/admin/oauth-429/config'
const historyURL = '/admin/oauth-429/history'
const config: OAuth429Config = {
  revision: 6, enabled: false, min_samples: 20, error_percent: 80, rate_limit_percent: 80,
  limit_concurrency: false, target_concurrency: 1, limit_models: false, allowed_models: null,
  remove_groups: false, group_ids: null,
}
const at = '2026-06-01T12:00:00Z'
function episode(id: number): OAuth429HistoryItem {
  return {
    trigger_id: `trigger-${id}`, account_id: id, account_epoch: 2, model: 'gpt-6-sol', endpoint: '/v1/responses',
    state: 'complete', reason: 'five_consecutive_429', revision: 5, window_start: '2026-06-01T11:00:00Z',
    triggered_at: at, sample_count: 25, error_count: 22, limited_count: 20,
    runs: Array.from({ length: 5 }, () => ({ started_at: at, http_status: 429, verdict: 'rate_limited' })),
    actual_actions: { selected_group_ids: [9, 11], before: { concurrency: 8, group_ids: [9] }, after: { concurrency: 2, group_ids: [] } },
  }
}
function render() {
  return mount(OAuth429ReviewView, { global: { plugins: [createI18n({ legacy: false, messages: { en, zh }, locale: 'en' })] } })
}

beforeEach(() => {
  client.get.mockReset().mockImplementation(async (url: string) => ({ data: url === configURL ? config : { items: [] } }))
  client.put.mockReset().mockImplementation(async (_url: string, body: OAuth429Config) => ({ data: { ...body, revision: 7 } }))
})

describe('OAuth 429 review', () => {
  it('saves only the actions chosen by the operator with the loaded revision', async () => {
    const page = render()
    await flushPromises()
    await page.get('[name="enabled"]').setValue(true)
    await page.get('[name="limit_models"]').setValue(true)
    await page.get('[name="allowed_models"]').setValue('gpt-6-sol')
    await page.get('[name="limit_models"]').setValue(false)
    await page.get('[name="remove_groups"]').setValue(true)
    await page.get('[name="group_ids"]').setValue('12,23')
    expect(client.put).not.toHaveBeenCalled()
    await page.get('form').trigger('submit')
    await flushPromises()
    expect(client.put).toHaveBeenCalledWith(configURL, {
      ...config, enabled: true, allowed_models: [], remove_groups: true, group_ids: [12, 23],
    })
    expect(page.text()).toContain('Revision 7')
    expect(page.text()).toContain('Review policy saved.')
  })

  it.each([
    ['limit_models', 'allowed_models', '*'], ['remove_groups', 'group_ids', '4,4'],
    ['remove_groups', 'group_ids', '1.5'], ['limit_models', 'allowed_models', ''],
    ['limit_concurrency', 'target_concurrency', '0'],
  ])('rejects invalid %s target %s=%s before sending a PUT', async (action, field, input) => {
    const page = render()
    await flushPromises()
    await page.get(`[name="${action}"]`).setValue(true)
    await page.get(`[name="${field}"]`).setValue(input)
    await page.get('form').trigger('submit')
    expect(client.put).not.toHaveBeenCalled()
    expect(page.get('[role="alert"]').text()).not.toBe('')
  })

  it('requires a reload after a revision conflict and hides service error details', async () => {
    client.put.mockRejectedValueOnce({ status: 409, message: 'private-detail' })
    const page = render()
    await flushPromises()
    await page.get('form').trigger('submit')
    await flushPromises()
    expect(page.get('button[type="submit"]').attributes('disabled')).toBeDefined()
    expect(page.text()).not.toContain('private-detail')
    client.get.mockResolvedValueOnce({ data: { ...config, revision: 10 } })
    await page.findAll('button').find(b => b.text() === 'Reload policy')!.trigger('click')
    await flushPromises()
    expect(page.text()).toContain('Revision 10')
    expect(page.get('button[type="submit"]').attributes('disabled')).toBeUndefined()
  })

  it('shows trigger counters, every retest and recorded changes separately from current policy', async () => {
    const task = { ...episode(17), lease: 'private-lease', raw_answer: 'private-answer' }
    client.get.mockImplementation(async url => ({ data: url === configURL ? config : { items: [task] } }))
    const page = render()
    await flushPromises()
    expect(client.get).toHaveBeenCalledWith(historyURL, { params: { limit: 21, offset: 0 } })
    expect(page.get('summary').text()).toContain('Account #17 · gpt-6-sol')
    await page.get('summary').trigger('click')
    const evidence = page.get('details')
    expect(evidence.text()).toContain('Revision 5')
    expect(evidence.text()).toContain('25 responses, 22 HTTP errors, 20 HTTP 429')
    expect(evidence.text()).toContain('Five consecutive upstream HTTP 429 responses')
    const runs = evidence.findAll('ol > li')
    expect(runs).toHaveLength(5)
    expect(runs.every(r => r.text().includes('HTTP 429') && r.text().includes('Rate limited'))).toBe(true)
    expect(evidence.text()).toContain('Selected groups: 9, 11')
    expect(evidence.text()).toContain('Before: 8')
    expect(evidence.text()).toContain('After: 2')
    expect(evidence.text()).toContain('Before: 9')
    expect(evidence.text()).toContain('After: None')
    expect(page.html()).not.toContain('private-')
  })

  it('uses offset pagination and retries a failed history page without overwriting policy edits', async () => {
    const items = Array.from({ length: 21 }, (_, i) => episode(i + 1))
    client.get.mockImplementation(async url => ({ data: url === configURL ? config : { items } }))
    const page = render()
    await flushPromises()
    await page.get('[name="min_samples"]').setValue(40)
    expect(page.findAll('summary')).toHaveLength(20)
    client.get.mockRejectedValueOnce(new Error('private-details'))
    const button = (text: string) => page.findAll('button').find(b => b.text() === text)!
    await button('Next page').trigger('click')
    await flushPromises()
    expect(client.get).toHaveBeenLastCalledWith(historyURL, { params: { limit: 21, offset: 20 } })
    expect(page.text()).toContain('Could not load retest history.')
    expect(page.text()).not.toContain('private-details')
    client.get.mockResolvedValueOnce({ data: { items: [episode(21)] } })
    await button('Refresh history').trigger('click')
    await flushPromises()
    expect(page.get('summary').text()).toContain('Account #21')
    expect(button('Next page').attributes('disabled')).toBeDefined()
    await button('Previous page').trigger('click')
    await flushPromises()
    expect(page.findAll('summary')).toHaveLength(20)
    expect((page.get('[name="min_samples"]').element as HTMLInputElement).value).toBe('40')
  })
})
