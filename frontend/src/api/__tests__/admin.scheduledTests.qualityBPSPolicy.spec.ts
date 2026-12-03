import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { scheduledTestsAPI } from '@/api/admin/scheduledTests'
import ScheduledTestsPanel from '@/components/admin/account/ScheduledTestsPanel.vue'
import en from '@/i18n/locales/en'

// Exercise the real scheduledTests client and both levels of policy editors.
const http = vi.hoisted(() => ({ get: vi.fn(), post: vi.fn(), put: vi.fn() }))
vi.mock('@/api/client', () => ({ apiClient: http }))
vi.mock('@/api/admin', () => ({ adminAPI: { get scheduledTests() { return scheduledTestsAPI } } }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showSuccess: vi.fn(), showError: vi.fn() }) }))

enableAutoUnmount(afterEach)
beforeEach(() => {
  vi.resetAllMocks()
  http.get.mockResolvedValue({ data: [] })
  http.post.mockResolvedValue({ data: { id: 56 } })
})

async function openPlans() {
  const dialog = mount(ScheduledTestsPanel, {
    props: { show: true, accountId: 9, modelOptions: [{ label: 'Probe model', value: 'probe-id' }] },
    global: {
      plugins: [createI18n({ legacy: false, locale: 'en', messages: { en } })],
      stubs: {
        BaseDialog: { template: '<div><slot /></div>' },
        ConfirmDialog: true, Icon: true, HelpTooltip: true, Toggle: true, QualityHistory: true,
        Select: {
          props: ['modelValue', 'options'], emits: ['update:modelValue'],
          template: `<select name="plan-model" :value="modelValue" @change="$emit('update:modelValue', $event.target.value)"><option v-for="option in options" :key="option.value" :value="option.value">{{ option.label }}</option></select>`,
        },
      },
    },
  })
  await flushPromises()
  const button = (label: string) => {
    const found = dialog.findAll('button').find(item => item.text().trim() === label)
    if (!found) throw new Error(`Missing button: ${label}`)
    return found
  }
  return { dialog, button }
}

describe('scheduled test BPS policy requests', () => {
  it('posts the configured BPS scope, thresholds and restore options from the add form', async () => {
    const { dialog, button } = await openPlans()
    await button(en.admin.scheduledTests.addPlan).trigger('click')
    await dialog.get('[name="plan-model"]').setValue('probe-id')
    await dialog.get('[placeholder="*/30 * * * *"]').setValue('0 * * * *')
    await dialog.get('[name="test-mode"]').setValue('quality')
    await dialog.get('[name="quality-action"]').setValue('enable_bps')
    await dialog.get('[name="failure_threshold"]').setValue('0')
    expect(button(en.common.save).attributes('disabled')).toBeDefined()
    await dialog.get('[name="usage_percent"]').setValue('77.5')
    await dialog.get('[name="all_models"]').setValue(false)
    await dialog.get('[name="models"]').setValue('m-a\n m-b, m-a, ')
    await dialog.get('[name="auto_restore"]').setValue(true)
    await dialog.get('[name="pass_threshold"]').setValue('5')
    await dialog.get('[name="hold_on_usage"]').setValue(false)
    expect(button(en.common.save).attributes('disabled')).toBeUndefined()
    await button(en.common.save).trigger('click')
    await flushPromises()
    expect(http.post).toHaveBeenCalledWith('/admin/scheduled-test-plans', expect.objectContaining({
      account_id: 9, model_id: 'probe-id', enabled: false, auto_recover: false,
      quality: expect.objectContaining({ action: 'enable_bps', bps: {
        failure_threshold: 0, usage_percent: 77.5, require_all: false, all_models: false,
        models: ['m-a', 'm-b'], pass_threshold: 5, hold_on_usage: false, auto_restore: true,
      } }),
    }))
  })

  it('puts edits to a saved BPS policy with its quality epoch and discards the inactive model list', async () => {
    const plan = {
      id: 55, account_id: 9, model_id: 'probe-id', cron_expression: '0 * * * *', max_results: 50,
      enabled: true, auto_recover: false, quality_epoch: 7,
      quality: {
        quiz_version: 'quiz-v1', action: 'enable_bps', failure_threshold: 3, pass_threshold: 2, auto_restore: false,
        bps: { failure_threshold: 4, usage_percent: 85, require_all: false, all_models: false, models: ['saved'],
          pass_threshold: 3, hold_on_usage: true, auto_restore: false },
      },
    }
    http.get.mockResolvedValue({ data: [plan] })
    http.put.mockResolvedValue({ data: { ...plan, quality_epoch: 8 } })
    const { dialog, button } = await openPlans()
    await dialog.get(`[title="${en.admin.scheduledTests.editPlan}"]`).trigger('click')
    expect(dialog.get('textarea').element.value).toBe('saved')
    await dialog.get('[name="require_all"]').setValue(true)
    await dialog.get('[name="all_models"]').setValue(true)
    await button(en.common.save).trigger('click')
    await flushPromises()
    expect(http.put).toHaveBeenCalledWith('/admin/scheduled-test-plans/55', expect.objectContaining({
      quality_epoch: 7, quality: expect.objectContaining({ action: 'enable_bps', bps: {
        failure_threshold: 4, usage_percent: 85, require_all: true, all_models: true,
        models: [], pass_threshold: 3, hold_on_usage: true, auto_restore: false,
      } }),
    }))
  })
})
