import { flushPromises, mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import { excelBpsAPI, type ExcelBpsSettings } from '@/api/admin/excelBps'
import ExcelBpsSettingsPanel from '../ExcelBpsSettings.vue'

vi.mock('@/api/admin/excelBps', () => ({ excelBpsAPI: { settings: vi.fn(), saveSettings: vi.fn() } }))
vi.mock('vue-i18n', () => ({ useI18n: () => ({ t: (key: string) => key }) }))

describe('Excel 403 policy', () => {
  it('saves the move permission independently and preserves recovery settings', async () => {
    const policy: ExcelBpsSettings = { enabled: true, auto_disable_403: false, auto_move_on_403: false, recovery_probe: true, recovery_group_id: 8 }
    vi.mocked(excelBpsAPI.settings).mockResolvedValue(policy)
    vi.mocked(excelBpsAPI.saveSettings).mockImplementation(async value => value)
    const wrapper = mount(ExcelBpsSettingsPanel)
    await flushPromises()
    await wrapper.get('[name="auto_move_on_403"]').setValue(true)
    await wrapper.get('button').trigger('click')
    expect(excelBpsAPI.saveSettings).toHaveBeenCalledWith({ enabled: true, auto_disable_403: false, auto_move_on_403: true, recovery_probe: true, recovery_group_id: 8 })
  })
})
