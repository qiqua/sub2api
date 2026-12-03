import { mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import type { AdminGroup } from '@/types'
import ExcelBpsFields from '../ExcelBpsFields.vue'
import type { ExcelBpsPatch } from '../excelBpsConfig'

vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))
vi.mock('@/stores/auth', () => ({ useAuthStore: () => ({ isSimpleMode: false }) }))

const move = 'openai_excel_bps_auto_move_on_403'
const target = 'openai_excel_bps_403_target_group_id'
const field = (key: string) => `[name="${key}"]`
const groups = [{ id: 7, name: 'Excel', platform: 'openai', status: 'active' }] as AdminGroup[]

function editor(bulk = false, base: ExcelBpsPatch = {}) {
  const wrapper = mount(ExcelBpsFields, {
    props: { modelValue: {}, base, bulk, groups,
      'onUpdate:modelValue': (modelValue: ExcelBpsPatch) => { void wrapper.setProps({ modelValue }) },
    },
  })
  return wrapper
}

describe('Excel 403 group changes', () => {
  it('displays the one-hour recovery interval without sending it until edited', async () => {
    const key = 'openai_excel_bps_403_recovery_interval_minutes'
    const wrapper = editor()
    expect(wrapper.get<HTMLInputElement>(field(key)).element.value).toBe('60')
    expect(wrapper.props('modelValue')).toEqual({})
    await wrapper.get(field(key)).setValue('10080')
    expect(wrapper.props('modelValue')).toEqual({ [key]: 10080 })
    const bulk = editor(true)
    expect(bulk.get<HTMLInputElement>(field(key)).element.value).toBe('')
    await bulk.get(field(key)).setValue('1')
    expect(bulk.props('modelValue')).toEqual({ [key]: 1 })
    await bulk.get(field(key)).setValue('')
    expect(bulk.props('modelValue')).toEqual({})
  })

  it('requires a deliberate target and keeps recovery and disable settings independent', async () => {
    const wrapper = editor(false, { openai_excel_bps_recovery_group_id: 7 })
    await wrapper.get(field(move)).setValue(true)
    const select = wrapper.get<HTMLSelectElement>(field(target))
    expect(select.element.value).toBe('')
    expect(select.element.checkValidity()).toBe(false)
    expect(wrapper.props('modelValue')).toEqual({ [move]: true })
    await select.setValue('0')
    expect(select.element.checkValidity()).toBe(true)
    expect(wrapper.props('modelValue')).toEqual({ [move]: true, [target]: 0 })
    expect(wrapper.get<HTMLSelectElement>(field('openai_excel_bps_recovery_group_id')).element.value).toBe('7')
  })

  it('reads a stored zero and preserves it when editing another setting', async () => {
    const wrapper = editor(false, { [move]: true, [target]: 0 })
    expect(wrapper.get<HTMLSelectElement>(field(target)).element.value).toBe('0')
    await wrapper.get(field('openai_excel_bps_auto_disable_403')).setValue(true)
    expect(wrapper.props('modelValue')).toEqual({ openai_excel_bps_auto_disable_403: true })
  })

  it('can patch only the destination and undo either bulk change independently', async () => {
    const wrapper = editor(true)
    await wrapper.get(field(target)).setValue('7')
    expect(wrapper.props('modelValue')).toEqual({ [target]: 7 })
    await wrapper.get(field(move)).setValue('false')
    await wrapper.get(field(target)).setValue('0')
    expect(wrapper.props('modelValue')).toEqual({ [move]: false, [target]: 0 })
    await wrapper.get(field(target)).setValue('')
    expect(wrapper.props('modelValue')).toEqual({ [move]: false })
    await wrapper.get(field(move)).setValue('undefined')
    expect(wrapper.props('modelValue')).toEqual({})
  })
})
