import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import en from '@/i18n/locales/en'
import zh from '@/i18n/locales/zh'
import type { ScheduledTestPlan } from '@/types'
import type { AccountQualityAction, AccountQualityHold, AccountQualityRun } from '@/types/accountQuality'
import QualityHistory from '../QualityHistory.vue'

enableAutoUnmount(afterEach)
const api = vi.hoisted(() => ({
  listQualityRuns: vi.fn(), listQualityActions: vi.fn(), listQualityHolds: vi.fn(),
  runQualityNow: vi.fn(), releaseQuality: vi.fn(),
}))
vi.mock('@/api/admin', () => ({ adminAPI: { scheduledTests: api } }))

const plan: ScheduledTestPlan = {
  id: 17, account_id: 5, model_id: 'chat-alias', quality_epoch: 3,
  enabled: true, max_results: 50, auto_recover: false, cron_expression: '* * * * *',
  quality: { quiz_version: 'quiz-v1', action: 'group', selected_models: ['native-chat'], group_ids: [2, 7], failure_threshold: 4, pass_threshold: 2, auto_restore: true },
  created_at: '', updated_at: '', last_run_at: null, next_run_at: null,
}
const hold: AccountQualityHold = { kind: 'model', target: 'native-chat', run_id: 9, account_epoch: 4, plan_epoch: 2 }
const run: AccountQualityRun = {
  id: 9, plan_id: 17, account_id: 5, plan_epoch: 2, account_epoch: 4, source: 'manual', quiz_version: 'quiz-v1',
  requested_model: 'chat-alias', resolved_model: 'native-chat', path: 'openai_responses', verdict: 'unknown',
  started_at: '2026-11-01T10:00:00Z', finished_at: '2026-11-01T10:01:00Z', terminal_reason: 'lease_expired',
  questions: [{ id: 'math', prompt: 'Return a number', output: '<b>answer</b>', parsed: '42', verdict: 'fail', reason: 'wrong_answer', http_status: 200, truncated: true }],
}
const conflict: AccountQualityAction = {
  id: 15, plan_id: 17, account_id: 5, run_id: 9, actor_id: 0, kind: 'bps', target: 'native-chat',
  source: 'bps', operation: 'restore_conflict', reason: 'field_changed', conflict_fields: ['usage_percent'], created_at: '2026-11-01T11:00:00Z',
}

function deferred<T>() {
  let resolve!: (value: T) => void
  let reject!: (reason: unknown) => void
  const promise = new Promise<T>((res, rej) => { resolve = res; reject = rej })
  return { promise, resolve, reject }
}
function open(selected = plan, locale = 'en') {
  return mount(QualityHistory, {
    props: { plan: selected },
    global: { plugins: [createI18n({ legacy: false, messages: { en, zh }, locale })], stubs: { teleport: true, Icon: true } },
  })
}
type View = ReturnType<typeof open>
function button(view: View, name: string) {
  const matches = view.findAll('button').filter(b => b.text() === name)
  expect(matches).toHaveLength(1)
  return matches[0]
}
async function confirm(view: View, name: string) {
  const dialog = view.get('[role="dialog"]')
  const accept = dialog.findAll('button').find(b => b.text() === name)!
  await accept.trigger('click')
}

beforeEach(() => {
  vi.resetAllMocks()
  api.listQualityRuns.mockResolvedValue([])
  api.listQualityActions.mockResolvedValue([])
  api.listQualityHolds.mockResolvedValue([])
})

describe('quality evidence', () => {
  it('shows saved scope, ownership, quiz evidence, late status and only safe audit fields', async () => {
    api.listQualityRuns.mockResolvedValue([run])
    api.listQualityHolds.mockResolvedValue([{ ...hold, conflict_reason: 'account_epoch_changed' }])
    api.listQualityActions.mockResolvedValue([{ ...conflict, details: { before_state: 'private snapshot' } },
      { ...conflict, id: 16, operation: 'manual_release', actor_id: 21, conflict_fields: [] }])
    const view = open()
    await flushPromises()
    expect(api.listQualityRuns).toHaveBeenCalledWith(17, 50)
    expect(api.listQualityActions).toHaveBeenCalledWith(17, 50)
    expect(api.listQualityHolds).toHaveBeenCalledWith(17)
    for (const detail of view.findAll('details')) (detail.element as HTMLDetailsElement).open = true
    const text = view.text()
    for (const evidence of ['Plan #17', 'Account #5', 'Remove from selected groups', '2, 7', 'Holds owned by this plan',
      'Run #9', 'Earlier plan revision', 'Late results cannot take effect', 'Manual', run.started_at, run.finished_at!,
      'chat-alias', 'native-chat', 'openai_responses', 'quiz-v1', 'Question math', 'Return a number', '<b>answer</b>', 'Fail',
      '42', 'wrong_answer', '200', 'Output truncatedYes', 'Restore conflict', 'bps', 'usage_percent', 'Manual release', '#21',
      'The account or its group memberships changed after this hold.']) {
      expect(text).toContain(evidence)
    }
    expect(view.find('b').exists()).toBe(false)
    expect(text).not.toContain('private snapshot')
  })

  it('shows historical records and allows releasing remaining holds on a converted plan', async () => {
    api.listQualityHolds.mockResolvedValue([hold])
    api.listQualityRuns.mockResolvedValue([{ ...run, questions: null, finished_at: null, terminal_reason: '', verdict: 'running' }])
    const view = open({ ...plan, quality: null, enabled: false })
    await flushPromises()
    expect(view.text()).not.toContain('Run quiz now')
    expect(view.text()).toContain('In progress')
    expect(button(view, 'Release plan holds').element.disabled).toBe(false)
  })

  it('localizes the empty history and prevents a disabled plan from running', async () => {
    const view = open({ ...plan, enabled: false }, 'zh')
    await flushPromises()
    expect(view.text()).toContain('本计划暂无质量测验记录。')
    expect(button(view, '立即运行测验').element.disabled).toBe(true)
    expect(view.text()).not.toContain('解除计划限制')
  })

  it('fails closed on incomplete history and allows a clean refresh', async () => {
    api.listQualityHolds.mockRejectedValueOnce(new Error('secret response body'))
    const view = open()
    await flushPromises()
    expect(view.get('[role="alert"]').text()).toContain('Could not load quality history')
    expect(view.text()).not.toContain('secret response body')
    expect(button(view, 'Run quiz now').element.disabled).toBe(true)
    await button(view, 'Refresh history').trigger('click')
    await flushPromises()
    expect(view.find('[role="alert"]').exists()).toBe(false)
    expect(view.text()).toContain('This plan owns no active holds.')
  })
})

describe('quality operations', () => {
  it('can release BPS ownership without a model hold or an active quiz', async () => {
    const view = open({ ...plan, quality: { ...plan.quality!, action: 'enable_bps' } })
    await flushPromises()
    await button(view, 'Reset BPS rule').trigger('click')
    expect(view.get('[role="dialog"]').text()).toContain('pending consent request for plan #17')
    await confirm(view, 'Reset BPS rule')
    await flushPromises()
    expect(api.releaseQuality).toHaveBeenCalledWith(plan.id)
  })

  it.each(['run', 'release'] as const)('requires explicit %s confirmation and locks both operations through readback', async op => {
    api.listQualityHolds.mockResolvedValue([hold])
    const pending = deferred<void>()
    const request = op === 'run' ? api.runQualityNow : api.releaseQuality
    request.mockReturnValueOnce(pending.promise)
    const name = op === 'run' ? 'Run quiz now' : 'Release plan holds'
    const view = open()
    await flushPromises()
    await button(view, name).trigger('click')
    const message = view.get('[role="dialog"]').text()
    expect(message).toContain(op === 'run' ? 'may incur charges' : 'Other plans’ restrictions remain in effect')
    expect(request).not.toHaveBeenCalled()
    await button(view, 'Cancel').trigger('click')
    expect(request).not.toHaveBeenCalled()
    await button(view, name).trigger('click')
    await confirm(view, name)
    expect(request).toHaveBeenCalledTimes(1)
    expect(request).toHaveBeenCalledWith(17)
    expect(button(view, 'Run quiz now').element.disabled).toBe(true)
    expect(button(view, 'Release plan holds').element.disabled).toBe(true)
    const readback = deferred<AccountQualityHold[]>()
    api.listQualityHolds.mockReturnValueOnce(readback.promise)
    pending.resolve()
    await flushPromises()
    expect(button(view, 'Run quiz now').element.disabled).toBe(true)
    readback.resolve([])
    await flushPromises()
    expect(button(view, 'Run quiz now').element.disabled).toBe(false)
    expect(api.listQualityRuns).toHaveBeenCalledTimes(2)
    expect(api.listQualityActions).toHaveBeenCalledTimes(2)
    expect(view.text()).toContain('This plan owns no active holds.')
    expect(view.emitted('changed')?.length ?? 0).toBe(op === 'release' ? 1 : 0)
  })

  it.each([
    ['QUALITY_BUSY', 'A quality quiz is already running'],
    ['QUALITY_CONFLICT', 'The plan, account, or run changed'],
    ['private backend reason', 'Could not confirm the quiz result'],
  ])('uses safe operator guidance for %s', async (reason, message) => {
    api.runQualityNow.mockRejectedValueOnce({ reason, message: 'private upstream response' })
    const view = open()
    await flushPromises()
    await button(view, 'Run quiz now').trigger('click')
    await confirm(view, 'Run quiz now')
    await flushPromises()
    expect(view.get('[role="alert"]').text()).toContain(message)
    expect(view.text()).not.toContain('private')
  })
})

describe('quality selection lifetime', () => {
  it.each(['resolve', 'reject'] as const)('ignores obsolete history that later %ss, even after returning to the same plan', async outcome => {
    const old = deferred<AccountQualityRun[]>()
    api.listQualityRuns.mockReturnValueOnce(old.promise)
    const view = open()
    await view.setProps({ plan: { ...plan, id: 19 } })
    const current = deferred<AccountQualityRun[]>()
    api.listQualityRuns.mockReturnValueOnce(current.promise)
    await view.setProps({ plan })
    if (outcome === 'resolve') old.resolve([run]); else old.reject(new Error('stale'))
    await flushPromises()
    expect(view.get('[role="status"]').text()).toContain('Loading quality history')
    expect(view.text()).not.toContain('Run #9')
    expect(view.find('[role="alert"]').exists()).toBe(false)
    current.resolve([{ ...run, id: 31 }])
    await flushPromises()
    expect(view.text()).toContain('Run #31')
  })

  it('closes an unconfirmed action when the same plan changes', async () => {
    const view = open()
    await flushPromises()
    await button(view, 'Run quiz now').trigger('click')
    await view.setProps({ plan: { ...plan, quality_epoch: 4, enabled: false } })
    await flushPromises()
    expect(view.find('[role="dialog"]').exists()).toBe(false)
    expect(button(view, 'Run quiz now').element.disabled).toBe(true)
    expect(api.runQualityNow).not.toHaveBeenCalled()
  })

  it.each(['resolve', 'reject', 'unmount'] as const)('discards a pending release after replacement or unmount (%s)', async outcome => {
    api.listQualityHolds.mockResolvedValueOnce([hold])
    const pending = deferred<void>()
    api.releaseQuality.mockReturnValueOnce(pending.promise)
    const view = open()
    await flushPromises()
    await button(view, 'Release plan holds').trigger('click')
    await confirm(view, 'Release plan holds')
    if (outcome === 'unmount') view.unmount()
    else await view.setProps({ plan: { ...plan, quality_epoch: 4 } })
    if (outcome === 'reject') pending.reject(new Error('obsolete')); else pending.resolve()
    await flushPromises()
    expect(view.emitted('changed')).toBeUndefined()
    expect(api.listQualityHolds).toHaveBeenCalledTimes(outcome === 'unmount' ? 1 : 2)
    if (outcome !== 'unmount') {
      expect(view.get('[role="status"]').text()).toBe('')
      expect(view.find('[role="alert"]').exists()).toBe(false)
      expect(button(view, 'Run quiz now').element.disabled).toBe(false)
    }
  })
})
