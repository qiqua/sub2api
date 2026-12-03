import { flushPromises, mount } from '@vue/test-utils'
import { createI18n } from 'vue-i18n'
import { beforeEach, expect, it, vi } from 'vitest'
import en from '@/i18n/locales/en'
import ExcelBpsAuthorization from '../ExcelBpsAuthorization.vue'

const api = vi.hoisted(() => ({ status: vi.fn(), authorize: vi.fn() }))
vi.mock('@/api/admin/excelBps', () => ({ excelBpsAPI: api, readExcelBpsCallback: vi.fn() }))

beforeEach(() => vi.resetAllMocks())

it('opens consent for the requesting plan only after an administrator checks consent', async () => {
  const pending = { state: 'missing', ready: false, reason: 'authorization_required', configured: true,
    authorize_allowed: true, probe_allowed: false, history: [], preparation: { plan_id: 17 } }
  api.status.mockResolvedValueOnce(pending).mockResolvedValueOnce({ ...pending, preparation: { plan_id: 17, awaiting_callback: true } })
  api.authorize.mockResolvedValue({ url: 'https://auth.openai.com/oauth/authorize' })
  const view = mount(ExcelBpsAuthorization, { props: { accountId: 29 }, global: {
    plugins: [createI18n({ legacy: false, locale: 'en', messages: { en } })],
  } })
  await flushPromises()
  expect(view.text()).toContain('Quality plan #17 reached its threshold')
  expect(view.text()).toContain('Native route')
  const prepare = view.get('fieldset button')
  expect((prepare.element as HTMLButtonElement).disabled).toBe(true)
  expect(view.find('a').exists()).toBe(false)
  expect(api.authorize).not.toHaveBeenCalled()
  await view.get('input[type=checkbox]').setValue(true)
  await prepare.trigger('click')
  await flushPromises()
  expect(api.authorize).toHaveBeenCalledWith(29)
  expect(view.get('a').attributes('href')).toBe('https://auth.openai.com/oauth/authorize')
  expect(view.text()).toContain('Complete the provider redirect')
  expect(view.text()).toContain('Native route')
  view.unmount()
})
