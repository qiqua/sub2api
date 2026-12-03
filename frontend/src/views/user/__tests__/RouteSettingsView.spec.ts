import { EventEmitter, once } from 'node:events'
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { ApiKey } from '@/types'
import RouteSettingsView from '../RouteSettingsView.vue'

const http = vi.hoisted(() => ({ get: vi.fn(), put: vi.fn() }))
vi.mock('@/api/client', () => ({ apiClient: http }))
vi.mock('@/components/layout/AppLayout.vue', () => ({ default: { template: '<main><slot /></main>' } }))

type Route = Pick<ApiKey, 'group_id' | 'routing_mode' | 'auto_route_group_ids'>
type StoredKey = Route & Pick<ApiKey, 'id' | 'name' | 'key'>
function key(id: number, route: Partial<Route> = {}): StoredKey {
  return {
    id, name: `Key ${id}`, key: `credential-not-for-display-${id}`, group_id: 10,
    routing_mode: 'fixed', auto_route_group_ids: [], ...route,
  }
}
const groups = [
  { id: 10, name: 'East', platform: 'openai', status: 'active' },
  { id: 11, name: 'West', platform: 'openai', status: 'active' },
  { id: 12, name: 'North', platform: 'openai', status: 'active' },
  { id: 20, name: 'Other platform', platform: 'anthropic', status: 'active' },
]
let rows: StoredKey[]
let wrapper: VueWrapper

async function openPage() {
  wrapper = mount(RouteSettingsView, { global: { stubs: { Icon: true } } })
  await flushPromises()
}
const primary = () => wrapper.get<HTMLSelectElement>('#route-primary')
const keySelect = () => wrapper.get<HTMLSelectElement>('#route-key')
const save = () => wrapper.get<HTMLButtonElement>('button.btn-primary')
const mode = () => wrapper.get('[role="switch"]')
const fallback = (id: number) => wrapper.get<HTMLInputElement>(`input[value="${id}"]`)
const status = () => wrapper.get('[role="status"]').text()
function buttonNamed(text: string) {
  const button = wrapper.findAll('button').find(button => button.text() === text)
  if (!button) throw new Error(`Missing button: ${text}`)
  return button
}

beforeEach(() => {
  rows = [key(1), key(2, { group_id: 20 })]
  http.get.mockReset().mockImplementation(async (url, config) => {
    if (url === '/groups/available') return { data: groups }
    if (url !== '/keys') throw new Error(`Unexpected GET ${url}`)
    const { page, page_size: size } = config.params
    const items = rows.slice((page - 1) * size, page * size)
    return { data: { items: structuredClone(items), pages: Math.ceil(rows.length / size) } }
  })
  http.put.mockReset().mockImplementation(async (url, route: Route) => {
    const index = rows.findIndex(row => url === `/keys/${row.id}`)
    if (index < 0) throw new Error(`Unexpected PUT ${url}`)
    rows[index] = { ...rows[index], ...route }
    return { data: structuredClone(rows[index]) }
  })
})
afterEach(() => wrapper?.unmount())

describe('RouteSettingsView', () => {
  it('edits an auto route, sends only its routing fields and reads the saved selection after remount', async () => {
    await openPage()
    expect(wrapper.html()).not.toContain('credential-not-for-display')
    expect(save().element.disabled).toBe(true)
    await primary().setValue('11')
    await mode().trigger('click')
    expect(wrapper.find('input[value="11"]').exists()).toBe(false)
    expect(wrapper.find('input[value="20"]').exists()).toBe(false)
    expect(save().element.disabled).toBe(true)
    await save().trigger('click')
    expect(http.put).not.toHaveBeenCalled()
    await fallback(10).setValue(true)
    await save().trigger('click')
    await flushPromises()
    expect(http.put).toHaveBeenCalledWith('/keys/1', {
      group_id: 11, routing_mode: 'auto', auto_route_group_ids: [10],
    })
    expect(status()).toBe('路由已保存')
    expect(save().element.disabled).toBe(true)
    wrapper.unmount()
    await openPage()
    expect(primary().element.value).toBe('11')
    expect(mode().attributes('aria-checked')).toBe('true')
    expect(fallback(10).element.checked).toBe(true)
    expect(save().element.disabled).toBe(true)
    expect(status()).toBe('')
  })

  it('keeps the failed draft retryable and never reports success for a rejected PUT', async () => {
    http.put.mockRejectedValueOnce(new Error('Permission denied'))
    await openPage()
    await primary().setValue('11')
    await save().trigger('click')
    await flushPromises()
    expect(wrapper.get('[role="alert"]').text()).toContain('Permission denied')
    expect(status()).toBe('')
    expect(primary().element.value).toBe('11')
    expect(save().element.disabled).toBe(false)
    await save().trigger('click')
    await flushPromises()
    expect(status()).toBe('路由已保存')
    expect(wrapper.find('[role="alert"]').exists()).toBe(false)
    await primary().setValue('12')
    expect(status()).toBe('')
  })

  it('does not discard an inaccessible saved fallback or convert invalid auto to fixed', async () => {
    rows = [key(1, { group_id: 99, routing_mode: 'auto', auto_route_group_ids: [98] })]
    await openPage()
    expect(primary().element.value).toBe('99')
    expect(fallback(98).element.checked).toBe(true)
    expect(save().element.disabled).toBe(true)
    await primary().setValue('10')
    await fallback(11).setValue(true)
    expect(save().element.disabled).toBe(true)
    await fallback(98).setValue(false)
    expect(save().element.disabled).toBe(false)
    await primary().setValue('20')
    expect(mode().attributes('aria-checked')).toBe('true')
    expect(save().element.disabled).toBe(true)
    await fallback(11).setValue(false)
    expect(save().element.disabled).toBe(true)
    await mode().trigger('click')
    await save().trigger('click')
    await flushPromises()
    expect(http.put).toHaveBeenCalledTimes(1)
    expect(http.put).toHaveBeenCalledWith('/keys/1', { group_id: 20, routing_mode: 'fixed', auto_route_group_ids: [] })
  })

  it('keeps the intended route when the response does not confirm the requested change', async () => {
    http.put.mockResolvedValueOnce({ data: key(1) })
    await openPage()
    await primary().setValue('11')
    await save().trigger('click')
    await flushPromises()
    expect(wrapper.get('[role="alert"]').text()).toContain('保存结果与所选路由不一致')
    expect(status()).toBe('')
    expect(primary().element.value).toBe('11')
    expect(save().element.disabled).toBe(false)
  })

  it.each(['switch key', 'edit again'])('does not overwrite the current draft when a PUT finishes after %s', async action => {
    const pending = new EventEmitter()
    http.put.mockImplementationOnce(async (_url, route: Route) => {
      await once(pending, 'finish')
      rows[0] = { ...rows[0], ...route }
      return { data: rows[0] }
    })
    await openPage()
    await primary().setValue('11')
    await save().trigger('click')
    expect(save().element.disabled).toBe(true)
    if (action === 'switch key') await keySelect().setValue('2')
    await primary().setValue('12')
    pending.emit('finish')
    await flushPromises()
    expect(keySelect().element.value).toBe(action === 'switch key' ? '2' : '1')
    expect(primary().element.value).toBe('12')
    expect(status()).toBe('')
    expect(save().element.disabled).toBe(false)
    await primary().setValue(action === 'switch key' ? '20' : '11')
    expect(save().element.disabled).toBe(true)
  })

  it('loads later keys on demand without fetching groups again or losing the current edit', async () => {
    rows = Array.from({ length: 21 }, (_, index) => key(index + 1))
    await openPage()
    expect(keySelect().text()).not.toContain('Key 21')
    await primary().setValue('12')
    await buttonNamed('加载更多 Key').trigger('click')
    await flushPromises()
    expect(primary().element.value).toBe('12')
    await keySelect().setValue('21')
    await primary().setValue('11')
    await save().trigger('click')
    await flushPromises()
    expect(http.put).toHaveBeenCalledWith('/keys/21', { group_id: 11, routing_mode: 'fixed', auto_route_group_ids: [] })
    expect(http.get.mock.calls.filter(([url]) => url === '/groups/available')).toHaveLength(1)
    expect(wrapper.html()).not.toContain('credential-not-for-display')
  })

  it('shows an empty account without fetching group details', async () => {
    rows = []
    await openPage()
    expect(wrapper.text()).toContain('当前账户没有 API Key')
    expect(wrapper.find('[role="alert"]').exists()).toBe(false)
    expect(http.get).not.toHaveBeenCalledWith('/groups/available')
    expect(save().element.disabled).toBe(true)
  })

  it.each(['/keys', '/groups/available'])('offers retry, not an empty account, when GET %s fails', async endpoint => {
    if (endpoint === '/groups/available') http.get.mockResolvedValueOnce({ data: { items: rows, pages: 1 } })
    http.get.mockRejectedValueOnce(new Error('Service unavailable'))
    await openPage()
    expect(wrapper.get('[role="alert"]').text()).toContain('Service unavailable')
    expect(wrapper.text()).not.toContain('当前账户没有 API Key')
    expect(save().element.disabled).toBe(true)
    await buttonNamed('重试').trigger('click')
    await flushPromises()
    expect(wrapper.find('[role="alert"]').exists()).toBe(false)
    expect(keySelect().element.value).toBe('1')
    expect(primary().element.value).toBe('10')
  })
})
