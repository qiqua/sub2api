import { flushPromises, mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import OAuthImportConfigView from '@/views/admin/OAuthImportConfigView.vue'
import CompletedOAuthImport from '@/components/admin/account/CompletedOAuthImport.vue'
import { getPolicy, patchPolicy, completeOpenAIImport, type OAuthImportPolicy } from '@/api/admin/oauthImportConfig'
import { getAll } from '@/api/admin/groups'
import { adminAPI } from '@/api/admin'

vi.mock('@/stores/auth', () => ({ useAuthStore: () => ({ isAdmin: true }) }))
vi.mock('@/stores/app', () => ({ useAppStore: () => ({ showSuccess: vi.fn() }) }))
vi.mock('@/composables/useOAuthImportMessages', () => ({ useOAuthImportMessages: () => ({ t: (s: string) => s, pauseReason: (s: string) => s }) }))
vi.mock('@/api/admin/groups', () => ({ getAll: vi.fn() }))
vi.mock('@/api/admin', () => ({ adminAPI: { accounts: { generateAuthUrl: vi.fn() } } }))
vi.mock('@/api/admin/oauthImportConfig', () => ({ importPlatforms: { openai: 'OpenAI', gemini: 'Gemini' }, getPolicy: vi.fn(), patchPolicy: vi.fn(), completeOpenAIImport: vi.fn() }))

const saved: OAuthImportPolicy = {
  enabled: true, group_ids: [], model_ids: ['gpt-5'], priority: 2, concurrency: null,
  rate_multiplier: 0.5, load_factor: null, json_auto_schedule: true, two_fa_auto_schedule: true,
  bps_enabled: true, bps_model_ids: ['gpt-5'], bps_all_models: false, bps_image: false, bps_search: false
}

beforeEach(() => { vi.clearAllMocks() })

describe('OAuth import settings', () => {
  it('sends only changed fields for the displayed platform', async () => {
    vi.mocked(getPolicy).mockResolvedValue(saved)
    vi.mocked(getAll).mockResolvedValue([])
    vi.mocked(patchPolicy).mockResolvedValue({ ...saved, json_auto_schedule: false })
    const view = mount(OAuthImportConfigView, { global: { stubs: { AppLayout: { template: '<main><slot /></main>' } } } })
    await flushPromises()
    const label = view.findAll('label').find(node => node.text().includes('admin.oauthImport.jsonSchedule'))
    expect(label).toBeDefined()
    await label!.get('input').setValue(false)
    await view.get('form').trigger('submit')
    await flushPromises()
    expect(patchPolicy).toHaveBeenCalledWith('openai', { json_auto_schedule: false })
    expect(view.get('button[type="submit"]').attributes('disabled')).toBeDefined()
  })

  it('rejects another session’s callback and submits the verified callback state', async () => {
    const redirect = 'http://localhost:1455/auth/callback'
    const query = new URLSearchParams({ state: 'bound-state', redirect_uri: redirect })
    vi.mocked(adminAPI.accounts.generateAuthUrl).mockResolvedValue({ auth_url: `https://auth.openai.com/oauth/authorize?${query}`, session_id: 'session' })
    vi.mocked(completeOpenAIImport).mockResolvedValue({ account_id: 18, created: true, schedulable: false, pause_reason: 'auto_schedule_disabled' })
    const view = mount(CompletedOAuthImport)
    await view.get('input').setValue('imported account')
    await view.get('form').trigger('submit')
    await flushPromises()
    await view.get('input[type="url"]').setValue(`${redirect}?state=other&code=test`)
    await view.get('form').trigger('submit')
    expect(completeOpenAIImport).not.toHaveBeenCalled()
    await view.get('input[type="url"]').setValue(`${redirect}?state=bound-state&code=test`)
    await view.get('form').trigger('submit')
    await flushPromises()
    expect(completeOpenAIImport).toHaveBeenCalledWith({ session_id: 'session', state: 'bound-state', code: 'test', name: 'imported account' })
    expect(view.get('[role="status"]').text()).toContain('auto_schedule_disabled')
  })
})
