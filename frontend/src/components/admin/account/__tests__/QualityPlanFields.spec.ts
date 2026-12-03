import { afterEach, describe, expect, it } from 'vitest'
import { enableAutoUnmount, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import en from '@/i18n/locales/en'
import zh from '@/i18n/locales/zh'
import type { AccountQualityConfig } from '@/types/accountQuality'
import QualityPlanFields from '../QualityPlanFields.vue'

enableAutoUnmount(afterEach)

function editor(modelValue: AccountQualityConfig | null = null) {
  const wrapper = mount(QualityPlanFields, {
    props: {
      modelValue,
      modelId: 'test-alias',
      modelOptions: [{ label: 'Test alias', value: 'test-alias' }],
      groupOptions: [{ value: 12, label: 'Batch' }, { value: 2, label: 'Interactive' }],
      'onUpdate:modelValue': (value: AccountQualityConfig | null) => { void wrapper.setProps({ modelValue: value }) },
    },
    global: { plugins: [createI18n({ legacy: false, messages: { en, zh }, locale: 'en' })] },
  })
  return wrapper
}

const defaults: AccountQualityConfig = {
  quiz_version: 'quiz-v1', action: 'observe', failure_threshold: 3, pass_threshold: 2, auto_restore: false,
}

describe('quality plan fields', () => {
  it('opts into observation without scheduling and returns to a connection-only plan', async () => {
    const form = editor()
    expect(form.emitted('update:modelValue')).toBeUndefined()
    expect(form.emitted('valid')?.at(-1)).toEqual([true])
    expect(form.find('[name="quality-action"]').exists()).toBe(false)
    await form.get('[name="test-mode"]').setValue('quality')
    expect(form.props('modelValue')).toEqual(defaults)
    expect(form.text()).toContain('upstream requests')
    expect(form.find('[name="failure-threshold"]').exists()).toBe(false)
    await form.get('[name="test-mode"]').setValue('connection')
    expect(form.props('modelValue')).toBeNull()
  })

  it('requires current resolved-model targets and explicit groups without requiring the test alias', async () => {
    const form = editor({ ...defaults, action: 'group' })
    const valid = () => form.emitted('valid')?.at(-1)?.[0]
    expect(valid()).toBe(false)
    expect(form.text()).toContain('resolved upstream model')
    const input = form.get('[name="evidence-model"]')
    await input.setValue('upstream/z')
    await input.trigger('keydown.enter')
    expect(valid()).toBe(false)
    await form.get('[name="target-group"][value="12"]').setValue(true)
    expect(valid()).toBe(true)
    for (const value of [' upstream/a ', 'upstream/z']) {
      await input.setValue(value)
      await input.trigger('keydown.enter')
    }
    await form.get('[name="target-group"][value="2"]').setValue(true)
    expect(form.props('modelValue')).toMatchObject({ selected_models: ['upstream/a', 'upstream/z'], group_ids: [2, 12] })
    await form.get('[name="quality-action"]').setValue('pause')
    expect(form.props('modelValue')).not.toHaveProperty('group_ids')
    expect(form.find('[name="target-group"]').exists()).toBe(false)
    await form.get('button[aria-label="Remove upstream/z"]').trigger('click')
    await form.get('button[aria-label="Remove upstream/a"]').trigger('click')
    expect(valid()).toBe(false)
    await form.get('[name="quality-action"]').setValue('model')
    expect(valid()).toBe(true)
    expect(form.props('modelValue')).not.toHaveProperty('selected_models')
  })

  it('blocks invalid and uncommitted evidence IDs including oversized UTF-8 IDs', async () => {
    const form = editor({ ...defaults, action: 'pause', selected_models: ['native'] })
    const input = form.get('[name="evidence-model"]')
    for (const value of ['gpt-*', 'gpt-?', 'one two', '模'.repeat(34)]) {
      await input.setValue(value)
      expect(form.emitted('valid')?.at(-1)).toEqual([false])
      await input.trigger('keydown.enter')
      expect(form.props('modelValue')?.selected_models).toEqual(['native'])
    }
    await input.setValue('模'.repeat(33))
    expect(form.emitted('valid')?.at(-1)).toEqual([false])
    await input.trigger('keydown.enter')
    expect(form.emitted('valid')?.at(-1)).toEqual([true])
  })

  it('requires a group when there are no options and preserves existing group IDs during edit', async () => {
    const original = { ...defaults, action: 'group' as const, selected_models: ['native'], group_ids: [41] }
    const form = editor(original)
    await form.setProps({ groupOptions: [] })
    expect(form.text()).toContain('Group #41')
    await form.get('[name="target-group"]').setValue(false)
    expect(form.emitted('valid')?.at(-1)).toEqual([false])
    expect(form.text()).toContain('no group options')
    expect(original.group_ids).toEqual([41])
    expect(form.props('modelValue')?.selected_models).not.toBe(original.selected_models)
  })

  it('prevents adding a 65th evidence model and permits replacement after removal', async () => {
    const form = editor({ ...defaults, action: 'pause', selected_models: Array.from({ length: 64 }, (_, i) => `m${i}`) })
    const input = form.get('[name="evidence-model"]')
    await input.setValue('replacement')
    await input.trigger('keydown.enter')
    expect(form.emitted('valid')?.at(-1)).toEqual([false])
    expect(form.props('modelValue')?.selected_models).toHaveLength(64)
    await form.get('button[aria-label="Remove m4"]').trigger('click')
    await input.trigger('keydown.enter')
    expect(form.emitted('valid')?.at(-1)).toEqual([true])
    expect(form.props('modelValue')?.selected_models).toContain('replacement')
  })

  it('preserves edit values, validates both thresholds, and only shows the enabled recovery policy', async () => {
    const original = { ...defaults, action: 'model' as const, failure_threshold: 9, pass_threshold: 4, auto_restore: true }
    const form = editor(original)
    expect((form.get('[name="failure-threshold"]').element as HTMLInputElement).value).toBe('9')
    expect((form.get('[name="pass-threshold"]').element as HTMLInputElement).value).toBe('4')
    for (const field of ['failure-threshold', 'pass-threshold']) {
      const input = form.get(`[name="${field}"]`)
      for (const value of ['', '0', '1001', '1.5']) {
        await input.setValue(value)
        expect(form.emitted('valid')?.at(-1)).toEqual([false])
      }
      for (const value of ['1', '1000']) {
        await input.setValue(value)
        expect(form.emitted('valid')?.at(-1)).toEqual([true])
      }
    }
    await form.get('[name="auto-restore"]').setValue(false)
    expect(form.find('[name="pass-threshold"]').exists()).toBe(false)
    expect(form.text()).toContain('manual review')
    expect(original).toMatchObject({ failure_threshold: 9, pass_threshold: 4, auto_restore: true })
  })

  it('forwards the independent BPS policy and its validity only for enable_bps', async () => {
    const form = editor({ ...defaults, action: 'pause', selected_models: ['native'], auto_restore: true })
    await form.get('[name="quality-action"]').setValue('enable_bps')
    const panel = form.getComponent({ name: 'QualityBPSPolicyPanel' })
    expect(form.find('[name="failure-threshold"]').exists()).toBe(false)
    expect(form.props('modelValue')).not.toHaveProperty('selected_models')
    await panel.get('[name="failure_threshold"]').setValue('0')
    expect(form.props('modelValue')?.bps?.failure_threshold).toBe(0)
    expect(form.emitted('valid')?.at(-1)).toEqual([false])
    await panel.get('[name="usage_percent"]').setValue('81.5')
    expect(form.props('modelValue')?.bps?.usage_percent).toBe(81.5)
    expect(form.emitted('valid')?.at(-1)).toEqual([true])
    await form.get('[name="quality-action"]').setValue('observe')
    expect(form.props('modelValue')).toEqual(defaults)
  })
})
