import { afterEach, describe, expect, it } from 'vitest'
import { enableAutoUnmount, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import en from '@/i18n/locales/en'
import zh from '@/i18n/locales/zh'
import { defaultQualityBPSPolicy, type QualityBPSPolicy } from '@/api/admin/qualityBPSPolicy'
import QualityBPSPolicyPanel from '../QualityBPSPolicyPanel.vue'

enableAutoUnmount(afterEach)

function editor(initial = defaultQualityBPSPolicy(), locale = 'en') {
  const panel = mount(QualityBPSPolicyPanel, {
    props: {
      modelValue: initial,
      'onUpdate:modelValue': (modelValue: QualityBPSPolicy) => { void panel.setProps({ modelValue }) },
    },
    global: { plugins: [createI18n({ legacy: false, messages: { en, zh }, locale })] },
  })
  return panel
}

describe('BPS policy editor', () => {
  it('requires at least one trigger and accepts fractional usage percentages', async () => {
    const panel = editor()
    expect(panel.emitted('valid')).toEqual([[true]])
    await panel.get('[name="failure_threshold"]').setValue('0')
    expect(panel.emitted('valid')?.at(-1)).toEqual([false])
    await panel.get('[name="usage_percent"]').setValue('72.5')
    expect(panel.emitted('valid')?.at(-1)).toEqual([true])
    expect(panel.props('modelValue')).toMatchObject({ failure_threshold: 0, usage_percent: 72.5 })
  })

  it.each([
    ['failure_threshold', '-1'], ['failure_threshold', '1.5'], ['failure_threshold', '101'],
    ['usage_percent', '-0.1'], ['usage_percent', '101'], ['usage_percent', ''],
    ['pass_threshold', '0'], ['pass_threshold', '101'], ['pass_threshold', '1.5'],
  ])('rejects %s = %s and accepts its upper bound', async (name, invalid) => {
    const panel = editor({ ...defaultQualityBPSPolicy(), auto_restore: true })
    const field = panel.get(`[name="${name}"]`)
    await field.setValue(invalid)
    expect(panel.emitted('valid')?.at(-1)).toEqual([false])
    await field.setValue('100')
    expect(panel.emitted('valid')?.at(-1)).toEqual([true])
  })

  it('keeps unfinished text through parent echoes, unrelated edits and scope switches', async () => {
    const initial = { ...defaultQualityBPSPolicy(), all_models: false, models: ['model-a'] }
    const panel = editor(initial)
    const draft = 'model-a\nmodel-b, model-a, '
    await panel.get('textarea').setValue(draft)
    const models = panel.props('modelValue').models
    expect(models).toEqual(['model-a', 'model-b'])
    await panel.get('[name="failure_threshold"]').setValue('4')
    expect(panel.props('modelValue').models).toBe(models)
    expect(panel.get('textarea').element.value).toBe(draft)
    await panel.get('[name="all_models"]').setValue(true)
    expect(panel.props('modelValue').models).toEqual([])
    await panel.get('[name="all_models"]').setValue(false)
    expect(panel.get('textarea').element.value).toBe(draft)
    expect(panel.props('modelValue').models).toEqual(['model-a', 'model-b'])
    expect(initial.models).toEqual(['model-a'])
    await panel.setProps({ modelValue: { ...initial, models: ['replacement'] } })
    expect(panel.get('textarea').element.value).toBe('replacement')
  })

  it.each(['', 'model*', 'model?', 'two words', '模'.repeat(34), Array.from({ length: 51 }, (_, i) => `m${i}`).join('\n')])(
    'rejects an invalid explicit scope and recovers with an exact model ID', async (draft) => {
      const panel = editor({ ...defaultQualityBPSPolicy(), all_models: false, models: ['saved'] })
      await panel.get('textarea').setValue(draft)
      expect(panel.emitted('valid')?.at(-1)).toEqual([false])
      await panel.get('textarea').setValue('模型-1')
      expect(panel.emitted('valid')?.at(-1)).toEqual([true])
    },
  )

  it('uses the selected locale and returns independent defaults for new plans', () => {
    const panel = editor(defaultQualityBPSPolicy(), 'zh')
    expect(panel.text()).toContain('连续失败轮数')
    expect(defaultQualityBPSPolicy().models).not.toBe(defaultQualityBPSPolicy().models)
  })
})
