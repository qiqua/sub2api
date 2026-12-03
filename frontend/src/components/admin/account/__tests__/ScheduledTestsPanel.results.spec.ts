import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, shallowMount } from '@vue/test-utils'

vi.mock('vue-i18n', async (importOriginal) => ({
  ...await importOriginal<typeof import('vue-i18n')>(),
  useI18n: () => ({ t: (key: string) => key }),
}))
enableAutoUnmount(afterEach)

function deferred<T>() {
  let resolve!: (value: T) => void
  let reject!: (reason: unknown) => void
  const promise = new Promise<T>((res, rej) => { resolve = res; reject = rej })
  return { promise, resolve, reject }
}

import ScheduledTestsPanel from '../ScheduledTestsPanel.vue'
import QualityHistory from '../QualityHistory.vue'
import QualityPlanFields from '../QualityPlanFields.vue'
import Select from '@/components/common/Select.vue'
import Input from '@/components/common/Input.vue'
const { listByAccount, listResults, create, update, showError, showSuccess } = vi.hoisted(() => ({
  listByAccount: vi.fn(), listResults: vi.fn(), create: vi.fn(), update: vi.fn(), showError: vi.fn(), showSuccess: vi.fn(),
}))
vi.mock('@/api/admin', () => ({ adminAPI: { scheduledTests: { listByAccount, listResults, create, update } } }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showError, showSuccess }) }))

async function openPanel() {
  const wrapper = shallowMount(ScheduledTestsPanel, {
    props: { show: false, accountId: 1, modelOptions: [] },
    global: { stubs: { BaseDialog: { template: '<div><slot /></div>' } } },
  })
  await wrapper.setProps({ show: true })
  await flushPromises()
  return wrapper
}
const result = (id: number) => ({ id, latency_ms: id, status: 'success', started_at: '2026-10-03T00:00:00Z' })

describe('scheduled test result selection', () => {
  beforeEach(() => {
    vi.resetAllMocks()
    listByAccount.mockResolvedValue([1, 2].map(id => ({ id, model_id: `model-${id}`, enabled: true })))
  })

  it.each(['resolve', 'reject'] as const)('ignores an old plan request that later %ss', async outcome => {
    const old = deferred<ReturnType<typeof result>[]>()
    listResults.mockReturnValueOnce(old.promise).mockResolvedValueOnce([result(22)])
    const wrapper = await openPanel()
    const headers = wrapper.findAll('.cursor-pointer')
    await headers[0].trigger('click')
    await headers[1].trigger('click')
    await flushPromises()
    const current = wrapper.html()
    if (outcome === 'resolve') old.resolve([result(11)])
    else old.reject(new Error('obsolete error'))
    await flushPromises()
    expect(wrapper.html()).toBe(current)
    expect(showError).not.toHaveBeenCalled()
  })

  it('keeps loading the current plan when the previous request completes', async () => {
    const old = deferred<ReturnType<typeof result>[]>()
    const current = deferred<ReturnType<typeof result>[]>()
    listResults.mockReturnValueOnce(old.promise).mockReturnValueOnce(current.promise)
    const wrapper = await openPanel()
    await wrapper.findAll('.cursor-pointer')[0].trigger('click')
    await wrapper.findAll('.cursor-pointer')[1].trigger('click')
    old.resolve([result(11)])
    await flushPromises()
    expect(wrapper.text()).toContain('common.loading')
    current.resolve([result(22)])
    await flushPromises()
    expect(wrapper.text()).not.toContain('common.loading')
  })

  it('invalidates a request when the same plan is collapsed and reopened', async () => {
    const old = deferred<ReturnType<typeof result>[]>()
    listResults.mockReturnValueOnce(old.promise).mockResolvedValueOnce([result(22)])
    const wrapper = await openPanel()
    const header = wrapper.findAll('.cursor-pointer')[0]
    await header.trigger('click')
    await header.trigger('click')
    await header.trigger('click')
    await flushPromises()
    const current = wrapper.html()
    old.resolve([result(11)])
    await flushPromises()
    expect(wrapper.html()).toBe(current)
  })

  it('ignores account lists returned after switching accounts', async () => {
    const old = deferred<{ id: number; model_id: string }[]>()
    listByAccount.mockReturnValueOnce(old.promise).mockResolvedValueOnce([{ id: 2, model_id: 'current' }])
    const wrapper = await openPanel()
    await wrapper.setProps({ accountId: 2 })
    await flushPromises()
    old.resolve([{ id: 1, model_id: 'obsolete' }])
    await flushPromises()
    expect(wrapper.text()).toContain('current')
    expect(wrapper.text()).not.toContain('obsolete')
  })

  it('opens quality evidence by default on a quality plan and discards late connection errors', async () => {
    listByAccount.mockResolvedValue([{ id: 12, model_id: 'model-12', quality: { action: 'observe' } }])
    const wrapper = await openPanel()
    await wrapper.get('button[aria-expanded]').trigger('click')
    expect(wrapper.findComponent(QualityHistory).props('plan').id).toBe(12)
    expect(listResults).not.toHaveBeenCalled()
    const old = deferred<never>()
    listResults.mockReturnValueOnce(old.promise)
    await wrapper.get('button[aria-pressed="false"]').trigger('click')
    expect(listResults).toHaveBeenCalledWith(12, 20)
    await wrapper.get('button[aria-pressed="false"]').trigger('click')
    old.reject(new Error('obsolete connection failure'))
    await flushPromises()
    expect(wrapper.findComponent(QualityHistory).exists()).toBe(true)
    expect(wrapper.find('[role="alert"]').exists()).toBe(false)
    expect(showError).not.toHaveBeenCalled()
  })

  it('creates a connection plan with the original defaults and requires opt-in for scheduled quality runs', async () => {
    const wrapper = await openPanel()
    const quality = { quiz_version: 'quiz-v1', action: 'observe', failure_threshold: 3, pass_threshold: 2, auto_restore: false }
    for (const config of [null, quality]) {
      await wrapper.get('button.btn-primary').trigger('click')
      wrapper.getComponent(Select).vm.$emit('update:modelValue', 'model-A')
      wrapper.findAllComponents(Input)[0].vm.$emit('update:modelValue', '0 * * * *')
      if (config) wrapper.getComponent(QualityPlanFields).vm.$emit('update:modelValue', config)
      await flushPromises()
      await wrapper.findAll('button').find(b => b.text() === 'common.save')!.trigger('click')
      await flushPromises()
    }
    const common = { account_id: 1, model_id: 'model-A', cron_expression: '0 * * * *', max_results: 100, auto_recover: false }
    expect(create.mock.calls).toEqual([[{ ...common, enabled: true }], [{ ...common, enabled: false, quality }]])
  })

  it('converts a quality plan back to connection, preserving existing scheduling fields and edit revision', async () => {
    const plan = { id: 4, model_id: 'model-A', cron_expression: '0 * * * *', enabled: true, max_results: 250,
      auto_recover: false, quality: { quiz_version: 'quiz-v1', action: 'model', failure_threshold: 3, pass_threshold: 2, auto_restore: false }, quality_epoch: 7 }
    listByAccount.mockResolvedValue([plan])
    update.mockResolvedValue({ ...plan, quality: null, quality_epoch: 8 })
    const wrapper = await openPanel()
    await wrapper.get('button[title="admin.scheduledTests.editPlan"]').trigger('click')
    wrapper.getComponent(QualityPlanFields).vm.$emit('update:modelValue', null)
    await flushPromises()
    await wrapper.findAll('button').find(b => b.text() === 'common.save')!.trigger('click')
    await flushPromises()
    expect(update).toHaveBeenCalledWith(4, { model_id: 'model-A', cron_expression: '0 * * * *', enabled: true,
      max_results: 250, auto_recover: false, quality: null, quality_epoch: 7 })
    expect(wrapper.text()).toContain('admin.qualityTests.connection')
  })
})
