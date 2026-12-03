import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import en from '@/i18n/locales/en'
import zh from '@/i18n/locales/zh'
import { bpsPoolAPI, type BPSPoolView } from '@/api/admin/bpsPool'
import BPSPoolPanel from '../BPSPoolPanel.vue'

vi.mock('@/api/admin/bpsPool', () => ({
  bpsPoolAPI: { get: vi.fn(), save: vi.fn(), remove: vi.fn(), probe: vi.fn(), options: vi.fn() },
}))

enableAutoUnmount(afterEach)
const api = vi.mocked(bpsPoolAPI)
const empty = (): BPSPoolView => ({ config: null, members: [] })
const saved = (): BPSPoolView => ({
  config: { mode: 'lease', proxy_ids: [41, 55], lease_seconds: 120 },
  members: [
    { proxy_id: 41, name: 'West', status: 'healthy', inflight: 2, expires_at: '2028-01-02T03:04:05Z' },
    { proxy_id: 55, name: '', status: 'missing', inflight: 0 },
  ],
})
const page = (id: number, name: string, current = 1, pages = 1) => ({
  items: [{ id, name }], total: pages, page: current, page_size: 50, pages,
})

async function panel(locale = 'en') {
  const wrapper = mount(BPSPoolPanel, {
    props: { accountId: 7 },
    global: { plugins: [createI18n({ legacy: false, messages: { en, zh }, locale })] },
  })
  await flushPromises()
  return wrapper
}

beforeEach(() => {
  vi.resetAllMocks()
  api.get.mockResolvedValue(saved())
  api.options.mockResolvedValue(page(82, 'North'))
})

describe('BPS exit pool editor', () => {
  it('shows saved process-local health, expiry and load, including missing members', async () => {
    const wrapper = await panel()
    expect(wrapper.text()).toContain('This process')
    expect(wrapper.get('[data-member="41"]').text()).toContain('Healthy')
    expect(wrapper.get('[data-member="41"]').text()).toContain('2 in flight')
    expect(wrapper.get('time').attributes('datetime')).toBe('2028-01-02T03:04:05Z')
    expect(wrapper.get('[data-member="55"]').text()).toContain('Missing')
    expect(wrapper.text()).not.toContain('SUB2API_BPS_HEALTH_URL')
    expect(api.probe).not.toHaveBeenCalled()
    expect(api.options).not.toHaveBeenCalled()
  })

  it('creates from explicit local selections, carries them across pages and validates the mode', async () => {
    api.get.mockResolvedValue(empty())
    api.options.mockResolvedValueOnce(page(41, 'West', 1, 2)).mockResolvedValueOnce(page(55, 'East', 2, 2))
    api.save.mockResolvedValue(saved())
    const wrapper = await panel()
    expect(wrapper.text()).toContain('saved proxy or direct connection setting')
    await wrapper.get('[data-action="edit"]').trigger('click')
    await flushPromises()
    await wrapper.get('[name="bps-option"]').setValue('41')
    await wrapper.get('[data-action="add"]').trigger('click')
    await wrapper.get('[data-action="next"]').trigger('click')
    await flushPromises()
    expect(api.options).toHaveBeenLastCalledWith(7, 2, '')
    await wrapper.get('[name="bps-option"]').setValue('55')
    await wrapper.get('[data-action="add"]').trigger('click')
    expect(wrapper.get('[data-action="save"]').attributes('disabled')).toBeDefined()
    await wrapper.get('[name="bps-mode"]').setValue('lease')
    expect((wrapper.get('[name="bps-lease"]').element as HTMLInputElement).value).toBe('900')
    for (const invalid of ['0', '86401', '1.5']) {
      await wrapper.get('[name="bps-lease"]').setValue(invalid)
      expect(wrapper.get('[data-action="save"]').attributes('disabled')).toBeDefined()
    }
    await wrapper.get('[name="bps-lease"]').setValue('120')
    await wrapper.get('[data-action="save"]').trigger('click')
    await flushPromises()
    expect(api.save).toHaveBeenCalledWith(7, saved().config)
    expect(wrapper.find('[name="bps-mode"]').exists()).toBe(false)
  })

  it('preserves the full draft across failed saves and manual probes and cancels locally', async () => {
    const probed = saved()
    probed.members[0].status = 'unconfigured'
    api.probe.mockResolvedValue(probed)
    api.save.mockRejectedValue(new Error('raw transport detail'))
    const wrapper = await panel()
    await wrapper.get('[data-action="edit"]').trigger('click')
    await flushPromises()
    await wrapper.get('[data-remove="55"]').trigger('click')
    await wrapper.get('[name="bps-mode"]').setValue('per_request')
    await wrapper.get('[data-action="save"]').trigger('click')
    await flushPromises()
    expect(api.save).toHaveBeenCalledWith(7, { mode: 'per_request', lease_seconds: 0, proxy_ids: [41] })
    expect(wrapper.get('[role="alert"]').text()).not.toContain('raw transport detail')
    await wrapper.get('[data-probe="41"]').trigger('click')
    await flushPromises()
    expect(api.probe).toHaveBeenCalledWith(7, 41)
    expect(wrapper.text()).toContain('SUB2API_BPS_HEALTH_URL')
    expect(wrapper.find('[data-remove="55"]').exists()).toBe(false)
    await wrapper.get('[data-action="cancel"]').trigger('click')
    await wrapper.get('[data-action="edit"]').trigger('click')
    expect(wrapper.get('[data-remove="55"]').exists()).toBe(true)
    expect((wrapper.get('[name="bps-lease"]').element as HTMLInputElement).value).toBe('120')
    expect(api.save).toHaveBeenCalledTimes(1)
  })

  it('requires confirmation before deleting and preserves saved state on failure', async () => {
    api.remove.mockRejectedValueOnce(new Error()).mockResolvedValueOnce(undefined)
    const wrapper = await panel()
    await wrapper.get('[data-action="delete"]').trigger('click')
    expect(wrapper.text()).toContain('New BPS requests will use the account’s saved proxy or direct connection setting.')
    await wrapper.get('[data-action="keep"]').trigger('click')
    expect(api.remove).not.toHaveBeenCalled()
    await wrapper.get('[data-action="delete"]').trigger('click')
    await wrapper.get('[data-action="confirm-delete"]').trigger('click')
    await flushPromises()
    expect(wrapper.get('[data-member="55"]').exists()).toBe(true)
    await wrapper.get('[data-action="confirm-delete"]').trigger('click')
    await flushPromises()
    expect(api.remove).toHaveBeenLastCalledWith(7)
    expect(wrapper.find('[data-member]').exists()).toBe(false)
    expect(wrapper.get('[data-action="edit"]').text()).toBe('Create pool')
  })

  it('never treats a failed read as an empty pool and ignores an obsolete probe response', async () => {
    api.get.mockRejectedValueOnce({ status: 403 })
    let finish!: (view: BPSPoolView) => void
    api.probe.mockImplementationOnce(() => new Promise(resolve => { finish = resolve }))
    const wrapper = await panel('zh')
    expect(wrapper.find('[data-action="edit"]').exists()).toBe(false)
    await wrapper.get('[data-action="reload"]').trigger('click')
    await flushPromises()
    await wrapper.get('[data-probe="41"]').trigger('click')
    api.get.mockResolvedValueOnce(empty())
    await wrapper.setProps({ accountId: 8 })
    await flushPromises()
    finish(saved())
    await flushPromises()
    expect(wrapper.find('[data-member]').exists()).toBe(false)
    expect(wrapper.get('[data-action="edit"]').text()).toBe('创建代理池')
  })
})
