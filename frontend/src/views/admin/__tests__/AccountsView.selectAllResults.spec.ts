import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { DOMWrapper, enableAutoUnmount, flushPromises, mount } from '@vue/test-utils'

import AccountsView from '../AccountsView.vue'

enableAutoUnmount(afterEach)
const session = vi.hoisted(() => ({ user: { id: 17 } as { id: number } | null }))

const {
  listAccounts,
  listWithEtag,
  batchRefresh,
  getBatchTodayStats,
  getUpstreamBillingProbeSettings,
  getAllProxies,
  getAllGroups,
  showError
} = vi.hoisted(() => ({
  listAccounts: vi.fn(),
  listWithEtag: vi.fn(),
  batchRefresh: vi.fn(),
  getBatchTodayStats: vi.fn(),
  getUpstreamBillingProbeSettings: vi.fn(),
  getAllProxies: vi.fn(),
  getAllGroups: vi.fn(),
  showError: vi.fn()
}))

vi.mock('@/api/admin', () => ({
  adminAPI: {
    accounts: {
      list: listAccounts,
      listWithEtag,
      getBatchTodayStats,
      getUpstreamBillingProbeSettings,
      batchDelete: vi.fn(),
      batchClearError: vi.fn(),
      batchRefresh,
      bulkUpdate: vi.fn()
    },
    proxies: {
      getAllWithCount: getAllProxies
    },
    groups: {
      getAll: getAllGroups
    }
  }
}))

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({
    showError,
    showSuccess: vi.fn(),
    showInfo: vi.fn()
  })
}))

vi.mock('@/stores/auth', () => ({
  useAuthStore: () => ({
    user: session.user,
    token: 'test-token'
  })
}))

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return {
    ...actual,
    useI18n: () => ({
      t: (key: string, params?: { count?: number; column?: string }) =>
        params?.count !== undefined ? `${key} (${params.count})` : params?.column ?? key
    })
  }
})

const makeAccounts = (count: number) => Array.from({ length: count }, (_, index) => ({
  id: index + 1,
  name: `account-${index + 1}`,
  platform: 'grok',
  type: 'oauth',
  status: 'active',
  schedulable: true,
  created_at: '2026-07-23T00:00:00Z',
  updated_at: '2026-07-23T00:00:00Z'
}))

const mountView = () => mount(AccountsView, {
  attachTo: document.body,
  global: {
    stubs: {
      AppLayout: { template: '<div><slot /></div>' },
      ConfirmDialog: true,
      AccountActionMenu: true,
      ImportDataModal: true,
      ReAuthAccountModal: true,
      AccountTestModal: true,
      AccountStatsModal: true,
      ScheduledTestsPanel: true,
      SyncFromCrsModal: true,
      TempUnschedStatusModal: true,
      ErrorPassthroughRulesModal: true,
      TLSFingerprintProfilesModal: true,
      CreateAccountModal: true,
      EditAccountModal: true,
      BulkEditAccountModal: true,
      PlatformTypeBadge: true,
      AccountCapacityCell: true,
      AccountStatusIndicator: true,
      AccountTodayStatsCell: true,
      AccountGroupsCell: true,
      AccountUsageCell: true,
      AccountPriorityCell: true,
      AccountHealthCheckModal: true,
      UpstreamBillingRateCell: true,
      HelpTooltip: true,
      Icon: true
    }
  }
})

const body = () => new DOMWrapper(document.body)
const nameHandle = () => body().get('th:nth-child(2) [role="separator"]')
const disclosure = () => body().get('button[aria-controls^="account-filters-"]')
const rows = () => body().findAll<HTMLInputElement>('tbody input[type="checkbox"]')

function bulkAction(action: string) {
  const label = `admin.accounts.bulkActions.${action}`
  const button = body().findAll('button').find(el => el.text() === label)
  if (!button) throw new Error(`Missing bulk action: ${label}`)
  return button
}

async function chooseFilter(label: string, option: string) {
  await body().get(`button[aria-label="admin.accounts.${label}"]`).trigger('click')
  const item = body().findAll('[role="listbox"] [role="option"]').find(el => el.text() === option)
  if (!item) throw new Error(`Missing filter option: ${option}`)
  await item.trigger('click')
}

describe('admin AccountsView select all filtered results', () => {
  beforeEach(() => {
    localStorage.clear()
    session.user = { id: 17 }
    listAccounts.mockReset()
    listWithEtag.mockReset()
    batchRefresh.mockReset()
    getBatchTodayStats.mockReset()
    getUpstreamBillingProbeSettings.mockReset()
    getAllProxies.mockReset()
    getAllGroups.mockReset()
    showError.mockReset()

    listWithEtag.mockResolvedValue({
      notModified: true,
      etag: null,
      data: null
    })
    getBatchTodayStats.mockResolvedValue({ stats: {} })
    getUpstreamBillingProbeSettings.mockResolvedValue({ enabled: true, interval_minutes: 30 })
    getAllProxies.mockResolvedValue([])
    getAllGroups.mockResolvedValue([])
  })

  afterEach(() => {
    vi.restoreAllMocks()
    vi.unstubAllGlobals()
    vi.useRealTimers()
  })

  it.each([
    { name: 'keeps only failed accounts selected', result: { total: 3, success: 2, failed: 1, errors: [{ account_id: 2, error: 'no refresh token available' }] }, expectedIds: [2] },
    { name: 'clears the selection after every account succeeds', result: { total: 3, success: 3, failed: 0 }, expectedIds: [] },
    { name: 'keeps the original selection when failure details are missing', result: { total: 3, success: 2, failed: 1 }, expectedIds: [1, 2, 3] },
  ])('$name after a batch token refresh and table reload', async ({ result, expectedIds }) => {
    listAccounts.mockResolvedValue({ items: makeAccounts(3), total: 3, page: 1, page_size: 20, pages: 1 })
    batchRefresh.mockResolvedValue(result)
    vi.spyOn(window, 'confirm').mockReturnValue(true)
    const wrapper = mountView()
    await flushPromises()
    await wrapper.get('thead input[type="checkbox"]').setValue(true)
    await bulkAction('refreshToken').trigger('click')
    await flushPromises()

    expect(batchRefresh).toHaveBeenCalledWith([1, 2, 3])
    expect(listAccounts).toHaveBeenCalledTimes(2)
    expect(rows().map(input => input.element.checked))
      .toEqual([1, 2, 3].map(id => expectedIds.includes(id)))
    if (result.failed > 0) {
      expect(showError).toHaveBeenCalledWith('admin.accounts.bulkActions.partialSuccess')
      await bulkAction('refreshToken').trigger('click')
      await flushPromises()
      expect(batchRefresh).toHaveBeenLastCalledWith(expectedIds)
    }
  })

  it('selects all matching IDs in one commit and clears the selection when filters change', async () => {
    const allAccounts = makeAccounts(45)
    listAccounts.mockImplementation(async (_page: number, pageSize: number) => {
      if (pageSize === 1000) {
        return {
          items: allAccounts,
          total: 45,
          page: 1,
          page_size: 1000,
          pages: 1
        }
      }
      return {
        items: allAccounts.slice(0, 20),
        total: 45,
        page: 1,
        page_size: 20,
        pages: 3
      }
    })

    const wrapper = mountView()
    await flushPromises()

    await bulkAction('selectAllResults (45)').trigger('click')
    await flushPromises()

    expect(wrapper.text()).toContain('admin.accounts.bulkActions.selectedAll (45)')
    expect(rows().every(row => row.element.checked)).toBe(true)
    expect(listAccounts).toHaveBeenCalledWith(1, 1000, expect.objectContaining({
      lite: '1',
      include_scheduler_score: '0'
    }))

    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
    listAccounts.mockResolvedValueOnce({ items: makeAccounts(1), total: 1, page: 1, page_size: 20, pages: 1 })
    await chooseFilter('allStatus', 'admin.accounts.status.error')

    expect(wrapper.text()).not.toContain('admin.accounts.bulkActions.selectedAll')
    expect(rows().every(row => !row.element.checked)).toBe(true)

    await vi.advanceTimersByTimeAsync(300)
    await flushPromises()
    expect(listAccounts).toHaveBeenCalledTimes(3)
    expect(wrapper.getComponent({ name: 'Pagination' }).props('total')).toBe(1)
    expect(rows()).toHaveLength(1)
  })

  it('keeps the original page selection when loading all results fails', async () => {
    const currentPage = makeAccounts(20)
    listAccounts.mockImplementation(async (_page: number, pageSize: number) => {
      if (pageSize === 1000) {
        throw new Error('load all failed')
      }
      return {
        items: currentPage,
        total: 45,
        page: 1,
        page_size: 20,
        pages: 3
      }
    })

    const wrapper = mountView()
    await flushPromises()

    await rows()[0].setValue(true)
    await bulkAction('selectCurrentPage').trigger('click')
    expect(wrapper.text()).toContain('admin.accounts.bulkActions.selected (20)')

    await bulkAction('selectAllResults (45)').trigger('click')
    await flushPromises()

    expect(wrapper.text()).toContain('admin.accounts.bulkActions.selected (20)')
    expect(rows().every(row => row.element.checked)).toBe(true)
    expect(showError).toHaveBeenCalledWith('admin.accounts.bulkActions.selectAllFailed')
  })

  it('preserves filters, a portal search draft, selection and the page when collapsing', async () => {
    vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] })
    listAccounts.mockResolvedValue({ items: makeAccounts(2), total: 40, page_size: 20, pages: 2 })
    localStorage.setItem('account-filter-values', JSON.stringify({ platform: 'openai', status: 'active' }))
    const page = mountView()
    await flushPromises()
    expect(disclosure().text()).toContain('common.activeFilterCount (2)')

    const search = page.get<HTMLInputElement>('input[placeholder="admin.accounts.searchAccounts"]')
    await search.setValue('   ')
    expect(disclosure().text()).toContain('common.activeFilterCount (2)')
    await search.setValue('team')
    await chooseFilter('allPrivacyModes', 'admin.accounts.privacyUnset')
    await chooseFilter('allGroups', 'admin.accounts.ungroupedGroup')
    await chooseFilter('allTypes', 'admin.accounts.oauthType')
    await vi.advanceTimersByTimeAsync(700)
    await flushPromises()
    expect(disclosure().text()).toContain('common.activeFilterCount (6)')
    await page.get('[aria-label="pagination.next"]').trigger('click')
    await flushPromises()
    expect(listAccounts).toHaveBeenLastCalledWith(2, 20, expect.objectContaining({
      platform: 'openai', status: 'active', search: 'team', type: 'oauth', privacy_mode: '__unset__', group: 'ungrouped'
    }), expect.anything())
    await rows()[0].setValue(true)
    const calls = listAccounts.mock.calls.length
    const status = page.get('[aria-label="admin.accounts.allStatus"]')
    await status.trigger('click')
    const draft = body().get<HTMLInputElement>('[role="listbox"] input')
    await draft.setValue('error')
    draft.element.focus()
    await disclosure().trigger('click')
    const panel = document.getElementById(disclosure().attributes('aria-controls')!)!
    expect(panel.style.display).toBe('none')
    expect(disclosure().attributes('aria-expanded')).toBe('false')
    expect(disclosure().text()).toContain('common.activeFilterCount (6)')
    expect(body().find('[role="listbox"]').exists()).toBe(false)
    expect(document.activeElement).toBe(disclosure().element)
    expect(page.get('[title="admin.accounts.moreActions"]').isVisible()).toBe(true)
    expect(page.get('[aria-current="page"]').text()).toBe('2')
    expect(rows()[0].element.checked).toBe(true)

    await disclosure().trigger('click')
    expect(panel.contains(search.element)).toBe(true)
    expect(search.element.value).toBe('team')
    await status.trigger('click')
    expect(body().get<HTMLInputElement>('[role="listbox"] input').element.value).toBe('error')
    await vi.advanceTimersByTimeAsync(700)
    expect(listAccounts).toHaveBeenCalledTimes(calls)
  })

  it('resizes the sticky name beside the fixed checkbox without sorting or changing selection', async () => {
    listAccounts.mockResolvedValue({ items: makeAccounts(2), total: 2, pages: 1 })
    const page = mountView()
    await flushPromises()
    const header = page.get<HTMLInputElement>('thead input[type="checkbox"]')
    await rows()[1].setValue(true)
    expect(header.element.indeterminate).toBe(true)
    expect(page.get('th:first-child').find('[role="separator"]').exists()).toBe(false)
    expect(page.get<HTMLTableColElement>('colgroup col:first-child').element.style.width).toBe('52px')
    expect(page.get<HTMLElement>('.table-wrapper').element.style.getPropertyValue('--select-col-width')).toBe('52px')
    expect(page.get('th:nth-child(2)').classes()).toContain('sticky-col-left-second')
    expect(page.get('tbody td:nth-child(2)').classes()).toContain('sticky-col-left-second')
    expect(page.get('th:last-child').classes()).toContain('sticky-col-right')
    await nameHandle().trigger('keydown', { key: 'ArrowRight' })
    expect(nameHandle().attributes('aria-valuenow')).toBe('228')
    expect(page.get<HTMLTableColElement>('colgroup col:nth-child(2)').element.style.width).toBe('228px')
    expect(listAccounts).toHaveBeenCalledTimes(1)
    expect(rows().map(row => row.element.checked)).toEqual([false, true])
    await header.setValue(true)
    expect(rows().map(row => row.element.checked)).toEqual([true, true])
    await header.setValue(false)
    expect(rows().map(row => row.element.checked)).toEqual([false, false])
    await page.get('th:nth-child(2)').trigger('click')
    await flushPromises()
    expect(listAccounts).toHaveBeenLastCalledWith(1, 20, expect.objectContaining({ sort_by: 'name', sort_order: 'desc' }), expect.anything())
  })

  it('restores a resized priority after hiding and showing it through the account tools', async () => {
    listAccounts.mockResolvedValue({ items: makeAccounts(1), total: 1, pages: 1 })
    const page = mountView()
    await flushPromises()
    const handle = '[role="separator"][aria-label="admin.accounts.columns.priority"]'
    await page.get(handle).trigger('keydown', { key: 'ArrowRight', shiftKey: true })
    await rows()[0].setValue(true)
    await page.get('[title="admin.accounts.moreActions"]').trigger('click')
    const columnToggle = body().findAll('button').find(el => el.text() === 'admin.accounts.columns.priority')!
    await columnToggle.trigger('click')
    expect(page.find(handle).exists()).toBe(false)
    await columnToggle.trigger('click')
    expect(page.get(handle).attributes('aria-valuenow')).toBe('144')
    expect(rows()[0].element.checked).toBe(true)
    expect(listAccounts).toHaveBeenCalledTimes(1)
  })

  it('restores the account width for the same user and isolates other users and anonymous mounts', async () => {
    listAccounts.mockResolvedValue({ items: [], total: 0, pages: 0 })
    for (const [id, expectedWidth] of [[17, 220], [23, 220], [null, 220], [null, 220], [17, 244]] as const) {
      session.user = id === null ? null : { id }
      const page = mountView()
      await flushPromises()
      expect(nameHandle().attributes('aria-valuenow')).toBe(String(expectedWidth))
      await nameHandle().trigger('keydown', { key: 'ArrowRight', shiftKey: true })
      expect(nameHandle().attributes('aria-valuenow')).toBe(String(expectedWidth + 24))
      page.unmount()
    }
  })

  it('keeps mobile card selection and returns focus from the search field before hiding it', async () => {
    const desktopQuery = window.matchMedia('(min-width: 768px)')
    vi.spyOn(window, 'matchMedia').mockImplementation(media => ({ ...desktopQuery, media, matches: false }))
    listAccounts.mockResolvedValue({ items: makeAccounts(2), total: 2, pages: 1 })
    const page = mountView()
    await flushPromises()
    expect(page.find('table').exists()).toBe(false)
    expect(page.find('[role="separator"]').exists()).toBe(false)
    const cardCheckbox = page.get<HTMLInputElement>('[data-field="select"] input[aria-label="account-2"]')
    await cardCheckbox.setValue(true)
    const search = page.get<HTMLInputElement>('input[placeholder="admin.accounts.searchAccounts"]')
    search.element.focus()
    await disclosure().trigger('click')
    expect(document.activeElement).toBe(disclosure().element)
    expect(search.isVisible()).toBe(false)
    expect(cardCheckbox.element.checked).toBe(true)
    await disclosure().trigger('click')
    expect(search.isVisible()).toBe(true)
    expect(listAccounts).toHaveBeenCalledTimes(1)
  })

  it('keeps filtering, selecting and resizing available with blocked browser storage at mount', async () => {
    vi.stubGlobal('localStorage', {
      getItem: () => { throw new DOMException('Storage disabled', 'SecurityError') },
      setItem: () => { throw new DOMException('Storage full', 'QuotaExceededError') }
    })
    listAccounts.mockResolvedValue({ items: makeAccounts(2), total: 2, pages: 1 })
    const page = mountView()
    await flushPromises()
    expect(listAccounts).toHaveBeenCalledWith(1, 20, expect.objectContaining({ include_scheduler_score: '0' }), expect.anything())
    expect(disclosure().text()).toContain('common.activeFilterCount (0)')
    await chooseFilter('allStatus', 'admin.accounts.status.error')
    await vi.waitFor(() => expect(listAccounts).toHaveBeenCalledTimes(2))
    expect(disclosure().text()).toContain('common.activeFilterCount (1)')
    await nameHandle().trigger('keydown', { key: 'ArrowRight' })
    expect(nameHandle().attributes('aria-valuenow')).toBe('228')
    await rows()[0].setValue(true)
    expect(page.text()).toContain('admin.accounts.bulkActions.selected (1)')
  })
})
