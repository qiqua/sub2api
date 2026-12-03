import { enableAutoUnmount, flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import UsageStatsView from '../UsageStatsView.vue'

const { snapshot, keys, groups } = vi.hoisted(() => ({ snapshot: vi.fn(), keys: vi.fn(), groups: vi.fn() }))
vi.mock('@/api', () => ({
  usageAPI: { getDashboardSnapshotV2: snapshot },
  keysAPI: { list: keys },
  userGroupsAPI: { getAvailable: groups },
}))
vi.mock('@/components/layout/AppLayout.vue', () => ({ default: { template: '<main><slot /></main>' } }))

enableAutoUnmount(afterEach)

const metrics = { requests: 3, input_tokens: 10, output_tokens: 5, cache_read_tokens: 2, cache_creation_tokens: 3, total_tokens: 20, cost: 8, actual_cost: 1.25 }
const day = { ...metrics, date: '2026-04-01' }
const model = { ...metrics, model: 'alpha' }
const report = {
  generated_at: '2026-04-02T12:00:00Z', start_date: '2026-03-04', end_date: '2026-04-02', granularity: 'day',
  trend: [day, { ...day, date: '2026-04-02' }], models: [model, { ...model, model: 'beta' }],
}

function mountView() {
  return mount(UsageStatsView, { global: { stubs: { Icon: true } } })
}
function select(wrapper: VueWrapper, label: string) {
  const field = wrapper.findAll('label').find(el => el.element.querySelector('span')?.textContent === label)
  if (!field) throw new Error(`Missing selector: ${label}`)
  return field.get('select')
}
function button(wrapper: VueWrapper, label: string) {
  const result = wrapper.findAll('button').find(el => el.text() === label)
  if (!result) throw new Error(`Missing button: ${label}`)
  return result
}
function metric(wrapper: VueWrapper, label: string) {
  const card = wrapper.findAll('article').find(el => el.get('p').text() === label)
  if (!card) throw new Error(`Missing metric: ${label}`)
  return card.text()
}

beforeEach(() => {
  vi.resetAllMocks()
  vi.useFakeTimers({ toFake: ['Date'] })
  vi.setSystemTime(new Date(2026, 3, 2, 12))
  keys.mockResolvedValue({ items: [{ id: 41, name: 'Research' }], pages: 1 })
  groups.mockResolvedValue([{ id: 9, name: 'West' }])
  snapshot.mockResolvedValue(report)
})
afterEach(() => vi.useRealTimers())

describe('UsageStatsView', () => {
  it('updates totals, details and row count together on refresh', async () => {
    const wrapper = mountView()
    await flushPromises()
    expect(metric(wrapper, '总请求数')).toContain('6')
    expect(metric(wrapper, '总 Token')).toContain('40')
    expect(metric(wrapper, '实际成本')).toContain('$2.500000')
    expect(metric(wrapper, '实际成本')).not.toContain('余额消耗')
    expect(wrapper.get('tbody tr').findAll('td').map(cell => cell.text())).toEqual([
      '2026-04-01', '3', '10', '5', '2', '3', '20', '13.3%', '$1.250000',
    ])
    const refresh = Promise.withResolvers<typeof report>()
    snapshot.mockReturnValueOnce(refresh.promise)
    await button(wrapper, '刷新').trigger('click')
    expect(wrapper.find('article').exists()).toBe(false)
    expect(wrapper.find('table').exists()).toBe(false)
    expect(wrapper.text()).not.toContain('最近刷新')
    refresh.resolve({ ...report, trend: [{ ...day, requests: 15, actual_cost: 25 }], models: [{ ...model, requests: 15, actual_cost: 25 }] })
    await flushPromises()
    expect(metric(wrapper, '总请求数')).toContain('15')
    expect(metric(wrapper, '实际成本')).toContain('$25.000000')
    expect(wrapper.get('tbody').text()).toContain('$25.000000')
    expect(wrapper.text()).toContain('共 1 条')
    expect(snapshot).toHaveBeenCalledTimes(2)
  })

  it('accepts filters during the initial request and after failure without displaying false empty results', async () => {
    const first = Promise.withResolvers<typeof report>()
    snapshot.mockReturnValueOnce(first.promise).mockRejectedValueOnce(new Error('usage unavailable'))
    const wrapper = mountView()
    await flushPromises()
    expect(wrapper.get('[role="status"]').text()).toContain('加载')
    expect(wrapper.find('article').exists()).toBe(false)
    expect(wrapper.text()).not.toContain('共 0 条')
    await select(wrapper, '计费来源').setValue('0')
    await flushPromises()
    expect(wrapper.get('[role="alert"]').text()).toContain('usage unavailable')
    expect(wrapper.text()).not.toContain('暂无用量数据')
    expect(wrapper.text()).not.toContain('共 0 条')
    first.resolve(report)
    await flushPromises()
    expect(wrapper.find('article').exists()).toBe(false)
    expect(wrapper.find('table').exists()).toBe(false)
    snapshot.mockResolvedValueOnce({ ...report, trend: [day], models: [model] })
    await select(wrapper, '压缩请求').setValue('false')
    await flushPromises()
    expect(snapshot).toHaveBeenLastCalledWith(expect.objectContaining({ billing_type: 0, native_compaction_v2: false }))
    expect(metric(wrapper, '实际成本')).toContain('余额消耗 $1.250000')
    expect(metric(wrapper, '实际成本')).not.toContain('订阅消耗')
    await select(wrapper, '计费来源').setValue('1')
    await flushPromises()
    expect(metric(wrapper, '实际成本')).toContain('订阅消耗 $2.500000')
    expect(metric(wrapper, '实际成本')).not.toContain('余额消耗')
    expect(wrapper.find('[role="alert"]').exists()).toBe(false)
  })

  it('ignores a late refresh failure after a newer filter succeeds', async () => {
    const wrapper = mountView()
    await flushPromises()
    const refresh = Promise.withResolvers<typeof report>()
    snapshot.mockReturnValueOnce(refresh.promise)
    await button(wrapper, '刷新').trigger('click')
    snapshot.mockResolvedValueOnce({ ...report, trend: [day], models: [model] })
    await select(wrapper, '模型').setValue('alpha')
    await flushPromises()
    refresh.reject(new Error('old request failed'))
    await flushPromises()
    expect(metric(wrapper, '实际成本')).toContain('$1.250000')
    expect(wrapper.get('tbody').text()).toContain('2026-04-01')
    expect(wrapper.find('[role="alert"]').exists()).toBe(false)
  })

  it('regroups the same snapshot locally and requests hourly buckets only for time details', async () => {
    const wrapper = mountView()
    await flushPromises()
    expect(wrapper.get('th').text()).toBe('日期')
    snapshot.mockResolvedValueOnce({ ...report, granularity: 'hour', trend: [{ ...day, date: '2026-04-02 09:00' }], models: [{ ...model, model: 'beta' }] })
    await wrapper.get('input[type="checkbox"]').setValue(true)
    await flushPromises()
    expect(snapshot).toHaveBeenLastCalledWith(expect.objectContaining({ granularity: 'hour' }))
    expect(wrapper.get('th').text()).toBe('小时')
    expect(wrapper.get('tbody').text()).toContain('2026-04-02 09:00')
    const grouping = wrapper.get('select[aria-label="明细分组"]')
    await grouping.setValue('model')
    expect(wrapper.get('th').text()).toBe('模型')
    expect(wrapper.get('tbody').text()).toContain('beta')
    expect(wrapper.find('input[type="checkbox"]').exists()).toBe(false)
    await grouping.setValue('date')
    expect(wrapper.get('th').text()).toBe('小时')
    expect(snapshot).toHaveBeenCalledTimes(2)
  })

  it('keeps available model choices when narrowing, including the selection on an empty response', async () => {
    const wrapper = mountView()
    await flushPromises()
    await select(wrapper, 'Key').setValue('41')
    await select(wrapper, '分组').setValue('9')
    await flushPromises()
    snapshot.mockResolvedValueOnce({ ...report, trend: [], models: [] })
    const field = select(wrapper, '模型')
    await field.setValue('alpha')
    await flushPromises()
    expect(snapshot).toHaveBeenLastCalledWith(expect.objectContaining({ api_key_id: 41, group_id: 9, model: 'alpha' }))
    expect(field.element.value).toBe('alpha')
    expect(field.text()).toContain('beta')
    expect(wrapper.text()).toContain('当前筛选范围暂无用量数据')
    expect(wrapper.text()).toContain('共 0 条')
    expect(metric(wrapper, '实际成本')).toContain('$0.000000')
    snapshot.mockResolvedValueOnce({ ...report, trend: [day], models: [{ ...model, model: 'gamma' }] })
    await button(wrapper, '清除筛选').trigger('click')
    await flushPromises()
    expect(field.element.value).toBe('')
    expect(field.text()).toContain('gamma')
    expect(field.text()).not.toContain('beta')
  })

  it('distinguishes an incomplete snapshot from a successful empty range and recovers on refresh', async () => {
    snapshot.mockResolvedValueOnce({ ...report, trend: undefined })
    const wrapper = mountView()
    await flushPromises()
    expect(wrapper.get('[role="alert"]').text()).toContain('不完整')
    expect(wrapper.find('article').exists()).toBe(false)
    expect(wrapper.text()).not.toContain('暂无用量数据')
    await button(wrapper, '刷新').trigger('click')
    await flushPromises()
    expect(metric(wrapper, '实际成本')).toContain('$2.500000')
    expect(wrapper.find('[role="alert"]').exists()).toBe(false)
  })

  it('does not query incomplete or reversed ranges; presets select inclusive local dates', async () => {
    const initial = Promise.withResolvers<typeof report>()
    snapshot.mockReturnValueOnce(initial.promise)
    const wrapper = mountView()
    const [from, to] = wrapper.findAll<HTMLInputElement>('input[type="date"]')
    expect(snapshot).toHaveBeenCalledWith(expect.objectContaining({ start_date: '2026-03-04', end_date: '2026-04-02' }))
    await from.setValue('')
    initial.resolve(report)
    await flushPromises()
    expect(wrapper.find('table').exists()).toBe(false)
    expect(wrapper.get('[role="alert"]').text()).toContain('日期')
    expect(button(wrapper, '刷新').element.disabled).toBe(true)
    expect(button(wrapper, '近 30 天').attributes('aria-pressed')).toBe('false')
    await from.setValue('2026-04-03')
    expect(snapshot).toHaveBeenCalledTimes(1)
    await button(wrapper, '近 7 天').trigger('click')
    await flushPromises()
    expect(from.element.value).toBe('2026-03-27')
    expect(to.element.value).toBe('2026-04-02')
    expect(button(wrapper, '近 7 天').attributes('aria-pressed')).toBe('true')
    expect(wrapper.find('[role="alert"]').exists()).toBe(false)
    expect(snapshot).toHaveBeenCalledTimes(2)
    await to.setValue('2026-04-01')
    expect(button(wrapper, '近 7 天').attributes('aria-pressed')).toBe('false')
    expect(snapshot).toHaveBeenLastCalledWith(expect.objectContaining({ end_date: '2026-04-01' }))
  })

  it('retains successful filter options and retries missing options independently of usage', async () => {
    keys.mockRejectedValueOnce(new Error('key list unavailable'))
    const wrapper = mountView()
    await flushPromises()
    expect(select(wrapper, '分组').text()).toContain('West')
    expect(wrapper.get('[role="alert"]').text()).toContain('key list unavailable')
    await button(wrapper, '刷新').trigger('click')
    await flushPromises()
    expect(wrapper.get('[role="alert"]').text()).toContain('key list unavailable')
    expect(wrapper.get('tbody').text()).toContain('$1.250000')
    keys.mockResolvedValueOnce({ items: [], pages: 2 }).mockResolvedValueOnce({ items: [{ id: 7, name: 'Archive' }], pages: 2 })
    await button(wrapper, '重试筛选项').trigger('click')
    await flushPromises()
    expect(select(wrapper, 'Key').text()).toContain('Archive')
    expect(wrapper.find('[role="alert"]').exists()).toBe(false)
    expect(groups).toHaveBeenCalledTimes(1)
    expect(snapshot).toHaveBeenCalledTimes(2)
  })
})
