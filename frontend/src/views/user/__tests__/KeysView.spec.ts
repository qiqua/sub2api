import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { nextTick } from 'vue'

import type { ApiKey, Group } from '@/types'
import { keysAPI } from '@/api'
import KeysView from '../KeysView.vue'

const {
  listKeys,
  createKeyRequest,
  updateKeyRequest,
  updateKey,
  getPublicSettings,
  getDashboardApiKeysUsage,
  getAvailableGroups,
  getUserGroupRates,
  showError,
  showSuccess,
  copyToClipboard,
  isCurrentStep,
  nextStep,
} = vi.hoisted(() => {
  const updateKeyRequest = vi.fn()
  return {
    listKeys: vi.fn(),
    createKeyRequest: vi.fn(),
    updateKeyRequest,
    updateKey: updateKeyRequest,
    getPublicSettings: vi.fn(),
    getDashboardApiKeysUsage: vi.fn(),
    getAvailableGroups: vi.fn(),
    getUserGroupRates: vi.fn(),
    showError: vi.fn(),
    showSuccess: vi.fn(),
    copyToClipboard: vi.fn(),
    isCurrentStep: vi.fn(),
    nextStep: vi.fn(),
  }
})

const messages: Record<string, string> = {
  'common.actions': 'Actions',
  'common.cancel': 'Cancel',
  'common.create': 'Create',
  'common.delete': 'Delete',
  'common.edit': 'Edit',
  'common.name': 'Name',
  'common.refresh': 'Refresh',
  'common.status': 'Status',
  'common.update': 'Update',
  'keys.apiKey': 'API Key',
  'keys.allGroups': 'All Groups',
  'keys.allStatus': 'All Status',
  'keys.columnSettings': 'Column Settings',
  'keys.createKey': 'Create API Key',
  'keys.created': 'Created',
  'keys.expiresAt': 'Expires',
  'keys.group': 'Group',
  'keys.groupRequired': 'Please select a group',
  'keys.id': 'ID',
  'keys.keyCreatedSuccess': 'API key created successfully',
  'keys.keyUpdatedSuccess': 'API key updated successfully',
  'keys.currentConcurrency': 'Current Concurrency',
  'keys.runningRequests': 'Running',
  'keys.keyLimit': 'Key limit',
  'keys.noKeyLimit': 'No limit',
  'keys.waitingRequests': 'Waiting',
  'keys.countUnavailable': 'Unavailable',
  'keys.nameLabel': 'Name',
  'keys.namePlaceholder': 'My API Key',
  'keys.primaryGroupLabel': 'Primary group',
  'keys.selectGroup': 'Select a group',
  'keys.lastUsedAt': 'Last Used',
  'keys.lastUsedIP': 'Last Used IP',
  'keys.autoRouting.title': 'Multi-group load balancing',
  'keys.autoRouting.description': 'Auto route description',
  'keys.autoRouting.candidateHint': 'Select same-platform candidates.',
  'keys.autoRouting.groupRequired': 'Please select at least one candidate group',
  'keys.autoRouting.noCandidates': 'No same-platform candidates',
  'keys.autoRouting.selectedHint': '{count}/{total}',
  'keys.autoRouting.badge': 'Auto {count} groups',
  'keys.autoRouting.badgeTitle': 'Auto routing enabled',
  'keys.rateLimitColumn': 'Rate Limit',
  'keys.searchPlaceholder': 'Search name or key...',
  'keys.status.active': 'Active',
  'keys.status.expired': 'Expired',
  'keys.status.inactive': 'Inactive',
  'keys.status.quota_exhausted': 'Quota exhausted',
  'keys.usage': 'Usage',
}

vi.mock('@/api', () => ({
  keysAPI: {
    list: listKeys,
    create: createKeyRequest,
    update: updateKeyRequest,
    delete: vi.fn(),
    toggleStatus: vi.fn(),
  },
  authAPI: {
    getPublicSettings,
  },
  usageAPI: {
    getDashboardApiKeysUsage,
  },
  userGroupsAPI: {
    getAvailable: getAvailableGroups,
    getUserGroupRates,
  },
}))

vi.mock('@/stores/app', () => ({
  useAppStore: () => ({
    showError,
    showSuccess,
  }),
}))

vi.mock('@/stores/onboarding', () => ({
  useOnboardingStore: () => ({
    isCurrentStep,
    nextStep,
  }),
}))

vi.mock('@/composables/useClipboard', () => ({
  useClipboard: () => ({
    copyToClipboard,
  }),
}))

vi.mock('vue-i18n', async () => {
  const actual = await vi.importActual<typeof import('vue-i18n')>('vue-i18n')
  return {
    ...actual,
    useI18n: () => ({
      t: (key: string) => messages[key] ?? key,
    }),
  }
})

const createApiKey = (): ApiKey => ({
  id: 1,
  user_id: 1,
  key: 'sk-test-key',
  name: 'test-key',
  group_id: null,
  routing_mode: 'fixed',
  auto_route_group_ids: [],
  status: 'active',
  ip_whitelist: [],
  ip_blacklist: [],
  last_used_at: null,
  last_used_ip: null,
  quota: 0,
  quota_used: 0,
  expires_at: null,
  created_at: '2026-06-27T00:00:00Z',
  updated_at: '2026-06-27T00:00:00Z',
  current_concurrency: 3,
  concurrency_limit: 0,
  rate_limit_5h: 0,
  rate_limit_1d: 0,
  rate_limit_7d: 0,
  usage_5h: 0,
  usage_1d: 0,
  usage_7d: 0,
  window_5h_start: null,
  window_1d_start: null,
  window_7d_start: null,
  reset_5h_at: null,
  reset_1d_at: null,
  reset_7d_at: null,
})

const createGroup = (id: number, name: string, platform: Group['platform'] = 'openai'): Group => ({
  id,
  name,
  description: null,
  platform,
  subscription_type: 'standard',
  rate_multiplier: 1,
  peak_rate_enabled: false,
  peak_start: '',
  peak_end: '',
  peak_rate_multiplier: 1,
} as Group)

const AppLayoutStub = {
  template: '<div><slot /></div>',
}

const TablePageLayoutStub = {
  template: `
    <div>
      <slot name="filters" />
      <slot name="actions" />
      <slot name="table" />
      <slot name="pagination" />
    </div>
  `,
}

const DataTableStub = {
  name: 'DataTable',
  props: { columns: Array, data: Array, selectedKeys: Array, selectable: Boolean, loading: Boolean },
  emits: ['sort', 'update:selectedKeys'],
  template: `
    <div>
      <div data-test="columns">{{ columns.map((col) => col.key).join(',') }}</div>
      <div data-test="columns-meta">{{ JSON.stringify(columns.map((col) => ({ key: col.key, sortable: !!col.sortable }))) }}</div>
      <button data-test="sort-current-concurrency" @click="$emit('sort', 'current_concurrency', 'asc')">
        Sort Current Concurrency
      </button>
      <div v-for="row in data" :key="row.id">
        <div
          v-if="columns.some((col) => col.key === 'id')"
          data-test="key-id"
        >
          <slot name="cell-id" :value="row.id" :row="row" />
        </div>
        <slot name="cell-name" :value="row.name" :row="row" />
        <slot name="cell-actions" :row="row" />
        <div data-test="current-concurrency">
          <slot name="cell-current_concurrency" :value="row.current_concurrency" :row="row" />
        </div>
        <div data-test="group-cell">
          <slot name="cell-group" :value="row.group_id" :row="row" />
        </div>
        <div data-test="usage">
          <slot name="cell-usage" :row="row" />
        </div>
        <div
          v-if="columns.some((col) => col.key === 'last_used_ip')"
          data-test="last-used-ip"
        >
          <slot name="cell-last_used_ip" :value="row.last_used_ip" :row="row" />
        </div>
        <div data-test="actions-cell">
          <slot name="cell-actions" :row="row" />
        </div>
      </div>
      <slot name="empty" />
    </div>
  `,
}

const SelectStub = {
  name: 'Select',
  props: ['modelValue', 'options'],
  emits: ['update:modelValue'],
  template: `
    <select v-bind="$attrs" :value="modelValue" @change="$emit('update:modelValue', Number.isNaN(Number($event.target.value)) ? $event.target.value : Number($event.target.value))">
      <option v-for="option in options" :key="option.value" :value="option.value">{{ option.label }}</option>
    </select>
  `,
}

const SearchInputStub = {
  name: 'SearchInput',
  props: ['modelValue'],
  emits: ['update:modelValue', 'search'],
  template: '<input :value="modelValue" @input="$emit(\'update:modelValue\', $event.target.value)" />',
}

const PaginationStub = {
  name: 'Pagination',
  props: ['page', 'total', 'pageSize'],
  emits: ['update:page', 'update:pageSize'],
  template: `
    <div>
      <button data-test="page-size-50" @click="$emit('update:pageSize', 50)">50</button>
      <button data-test="page-2" @click="$emit('update:page', 2)">Page 2</button>
    </div>
  `,
}

const IconStub = {
  props: ['name'],
  template: '<span data-test="icon">{{ name }}</span>',
}

const BaseDialogRenderStub = {
  name: 'BaseDialog',
  props: ['show', 'title'],
  emits: ['close'],
  template: '<div v-if="show" role="dialog"><button data-test="close-dialog" @click="$emit(\'close\')">Close</button><slot /><slot name="footer" /></div>',
}

const BulkEditKeysModalStub = {
  name: 'BulkEditKeysModal',
  props: ['show', 'selectedKeys', 'groups'],
  emits: ['close', 'updated'],
  template: '<div />',
}

const mountView = async (_options: { renderDialog?: boolean } = {}) => {
  const wrapper = mount(KeysView, {
    global: {
      stubs: {
        AppLayout: AppLayoutStub,
        TablePageLayout: TablePageLayoutStub,
        DataTable: DataTableStub,
        Pagination: PaginationStub,
        BaseDialog: BaseDialogRenderStub,
        ConfirmDialog: true,
        EmptyState: true,
        Select: SelectStub,
        SearchInput: SearchInputStub,
        Icon: IconStub,
        UseKeyModal: true,
        BulkEditKeysModal: BulkEditKeysModalStub,
        EndpointPopover: true,
        GroupBadge: true,
        GroupOptionItem: true,
        Teleport: true,
      },
    },
  })
  await flushPromises()
  await nextTick()
  return wrapper
}

const visibleColumnKeys = (wrapper: VueWrapper) =>
  wrapper.get('[data-test="columns"]').text().split(',').filter(Boolean)

const visibleColumnMeta = (wrapper: VueWrapper): Array<{ key: string; sortable: boolean }> =>
  JSON.parse(wrapper.get('[data-test="columns-meta"]').text())

const getButtonByText = (wrapper: VueWrapper, text: string) => {
  const button = wrapper.findAll('button').find((item) => item.text().includes(text))
  if (!button) {
    throw new Error(`Button not found: ${text}`)
  }
  return button
}

describe('user KeysView column settings', () => {
  beforeEach(() => {
    localStorage.clear()

    listKeys.mockReset()
    createKeyRequest.mockReset()
    updateKeyRequest.mockReset()
    getPublicSettings.mockReset()
    getDashboardApiKeysUsage.mockReset()
    getAvailableGroups.mockReset()
    getUserGroupRates.mockReset()
    showError.mockReset()
    showSuccess.mockReset()
    copyToClipboard.mockReset()
    isCurrentStep.mockReset()
    nextStep.mockReset()

    listKeys.mockResolvedValue({
      items: [createApiKey()],
      total: 1,
      page: 1,
      page_size: 20,
      pages: 1,
    })
    createKeyRequest.mockResolvedValue(createApiKey())
    updateKeyRequest.mockResolvedValue(createApiKey())
    getPublicSettings.mockResolvedValue({})
    getDashboardApiKeysUsage.mockResolvedValue({ stats: {} })
    getAvailableGroups.mockResolvedValue([])
    getUserGroupRates.mockResolvedValue({})
    isCurrentStep.mockReturnValue(false)
  })

  it.each([
    { platform: 'openai', choice: 'codexHttp', app: 'codex', webSocket: false },
    { platform: 'openai', choice: 'codexWebSocket', app: 'codex', webSocket: true },
    { platform: 'antigravity', choice: 'geminiCli', app: 'gemini', webSocket: undefined },
  ])('imports a $platform key to CC Switch after choosing $choice', async ({ platform, choice, app, webSocket }) => {
    listKeys.mockResolvedValueOnce({
      items: [{ ...createApiKey(), group_id: 1, group: { id: 1, name: 'Test group', platform } }],
      total: 1,
      page: 1,
      page_size: 20,
      pages: 1,
    })
    const wrapper = await mountView()
    const open = vi.spyOn(window, 'open').mockReturnValue(null)

    try {
      const importButton = getButtonByText(wrapper, 'keys.importToCcSwitch')
      await importButton.trigger('click')
      expect(wrapper.find('[role="dialog"]').exists()).toBe(true)
      await wrapper.get('[data-test="close-dialog"]').trigger('click')
      expect(wrapper.find('[role="dialog"]').exists()).toBe(false)
      expect(open).not.toHaveBeenCalled()

      await importButton.trigger('click')
      await getButtonByText(wrapper, `keys.ccsClientSelect.${choice}`).trigger('click')
      expect(wrapper.find('[role="dialog"]').exists()).toBe(false)
      expect(open).toHaveBeenCalledTimes(1)
      expect(open).toHaveBeenCalledWith(expect.stringMatching(/^ccswitch:\/\/v1\/import\?/), '_self')
      const params = new URL(open.mock.calls[0][0] as string).searchParams
      expect(params.get('app')).toBe(app)

      if (webSocket === undefined) {
        expect(params.get('endpoint')).toBe(`${window.location.origin}/antigravity`)
        expect(params.has('config')).toBe(false)
      } else {
        const { config } = JSON.parse(atob(params.get('config') || '')) as { config: string }
        const [, provider] = config.split('[model_providers.sub2api]\n')
        expect(provider).toContain(`\nsupports_websockets = ${webSocket}\n`)
        expect(provider).toContain(`base_url = "${window.location.origin}"`)
        expect(provider).toContain('experimental_bearer_token = "sk-test-key"')
      }
    } finally {
      open.mockRestore()
      wrapper.unmount()
    }
  })

  it.each([
    { choice: 'claudeCode', app: 'claude' },
    { choice: 'codexHttp', app: 'codex' },
    { choice: 'geminiCli', app: 'gemini' },
  ])('imports a composite key to CC Switch as $app after choosing $choice', async ({ choice, app }) => {
    listKeys.mockResolvedValueOnce({
      items: [{ ...createApiKey(), group_id: 1, group: { id: 1, name: 'Composite group', platform: 'composite' } }],
      total: 1,
      page: 1,
      page_size: 20,
      pages: 1,
    })
    const wrapper = await mountView()
    const open = vi.spyOn(window, 'open').mockReturnValue(null)

    try {
      await getButtonByText(wrapper, 'keys.importToCcSwitch').trigger('click')
      expect(wrapper.find('[role="dialog"]').exists()).toBe(true)
      expect(open).not.toHaveBeenCalled()
      const dialogText = wrapper.get('[role="dialog"]').text()
      expect(dialogText).toContain('keys.ccsClientSelect.claudeCode')
      expect(dialogText).toContain('keys.ccsClientSelect.codexHttp')
      expect(dialogText).toContain('keys.ccsClientSelect.geminiCli')
      expect(dialogText).not.toContain('keys.ccsClientSelect.codexWebSocket')

      await getButtonByText(wrapper, `keys.ccsClientSelect.${choice}`).trigger('click')
      expect(wrapper.find('[role="dialog"]').exists()).toBe(false)
      expect(open).toHaveBeenCalledTimes(1)
      const params = new URL(open.mock.calls[0][0] as string).searchParams
      expect(params.get('app')).toBe(app)

      if (app === 'claude' || app === 'gemini') {
        expect(params.get('endpoint')).toBe(window.location.origin)
        expect(params.has('config')).toBe(false)
      } else {
        const { config } = JSON.parse(atob(params.get('config') || '')) as { config: string }
        const [, provider] = config.split('[model_providers.sub2api]\n')
        expect(provider).toContain('\nsupports_websockets = false\n')
        expect(provider).toContain(`base_url = "${window.location.origin}"`)
      }
    } finally {
      open.mockRestore()
      wrapper.unmount()
    }
  })

  it.each([
    { initialStatus: 'quota_exhausted', status: 'active', formStatus: 'active' },
    { initialStatus: 'inactive', status: 'inactive', formStatus: 'inactive' },
    { initialStatus: 'active', status: 'active', formStatus: 'inactive' },
  ] as const)('syncs quota reset from $initialStatus to $status with form status $formStatus', async ({ initialStatus, status, formStatus }) => {
    const key: ApiKey = {
      ...createApiKey(), group_id: 1, quota: 10, quota_used: 10,
      status: initialStatus,
    }
    listKeys.mockResolvedValueOnce({ items: [key], total: 1, page: 1, page_size: 20, pages: 1 })
    updateKey.mockResolvedValue({ ...key, status, quota_used: 0 })
    const wrapper = await mountView({ renderDialog: true })
    await getButtonByText(wrapper, 'Edit').trigger('click')
    await wrapper.get('[data-tour="key-form-name"]').setValue('Unsaved name')
    const statusSelect = wrapper.findAllComponents({ name: 'Select' })
      .find((select) => select.props('options').length === 2 &&
        select.props('options')[0].value === 'active')!
    statusSelect.vm.$emit('update:modelValue', 'inactive')
    await wrapper.get('button[title="keys.resetQuotaUsed"]').trigger('click')
    const confirmation = wrapper.findAllComponents({ name: 'ConfirmDialog' })
      .find((dialog) => dialog.props('title') === 'keys.resetQuotaTitle')!
    confirmation.vm.$emit('confirm')
    await flushPromises()

    expect(updateKey).toHaveBeenNthCalledWith(1, key.id, { reset_quota: true })
    expect(wrapper.findComponent({ name: 'DataTable' }).props('data')[0])
      .toMatchObject({ status, quota_used: 0 })
    expect(statusSelect.props('modelValue')).toBe(formStatus)
    expect((wrapper.get('[data-tour="key-form-name"]').element as HTMLInputElement).value)
      .toBe('Unsaved name')

    await wrapper.get('#key-form').trigger('submit')
    await flushPromises()
    expect(updateKey).toHaveBeenNthCalledWith(2, key.id, expect.objectContaining({ name: 'Unsaved name', status: formStatus }))
    wrapper.unmount()
  })

  it('uses the default API key columns with low-frequency columns hidden', async () => {
    const wrapper = await mountView()

    expect(visibleColumnKeys(wrapper)).toEqual([
      'name',
      'key',
      'group',
      'current_concurrency',
      'usage',
      'expires_at',
      'status',
      'created_at',
      'actions',
    ])
    expect(visibleColumnKeys(wrapper)).not.toContain('rate_limit')
    expect(visibleColumnKeys(wrapper)).not.toContain('last_used_at')
    expect(visibleColumnKeys(wrapper)).not.toContain('last_used_ip')
    expect(visibleColumnKeys(wrapper)).not.toContain('id')
  })

  it('opens bulk editing with only selected visible keys', async () => {
    const wrapper = await mountView()
    const table = wrapper.findComponent({ name: 'DataTable' })
    expect(table.props('selectable')).toBe(true)
    table.vm.$emit('update:selectedKeys', [1, 99])
    await nextTick()
    await wrapper.get('[data-test="bulk-edit-keys"]').trigger('click')
    const modal = wrapper.findComponent({ name: 'BulkEditKeysModal' })
    expect(modal.props('show')).toBe(true)
    expect(modal.props('selectedKeys').map((key: ApiKey) => key.id)).toEqual([1])
    wrapper.unmount()
  })

  it.each(['filter', 'page size', 'sort'])('clears selection on %s changes', async (change) => {
    const wrapper = await mountView()
    const table = wrapper.findComponent({ name: 'DataTable' })
    table.vm.$emit('update:selectedKeys', [1])
    await nextTick()
    if (change === 'filter') {
      wrapper.findComponent({ name: 'SearchInput' }).vm.$emit('search')
    } else if (change === 'page size') {
      await wrapper.get('[data-test="page-size-50"]').trigger('click')
    } else {
      table.vm.$emit('sort', 'created_at', 'asc')
    }
    await flushPromises()
    expect(table.props('selectedKeys')).toEqual([])
    expect(wrapper.find('[data-test="bulk-edit-keys"]').exists()).toBe(false)
    wrapper.unmount()
  })

  it('removes successful keys from the selection and refreshes the table', async () => {
    listKeys.mockResolvedValue({
      items: [createApiKey(), { ...createApiKey(), id: 2, name: 'Second' }],
      total: 2, pages: 1
    })
    const wrapper = await mountView()
    const table = wrapper.findComponent({ name: 'DataTable' })
    table.vm.$emit('update:selectedKeys', [1, 2])
    await nextTick()
    await wrapper.get('[data-test="bulk-edit-keys"]').trigger('click')
    wrapper.findComponent({ name: 'BulkEditKeysModal' }).vm.$emit('updated', [1])
    await flushPromises()
    expect(listKeys).toHaveBeenCalledTimes(2)
    expect(table.props('selectedKeys')).toEqual([2])
    wrapper.unmount()
  })

  it('drops keys that are no longer visible after a refresh', async () => {
    const wrapper = await mountView()
    const table = wrapper.findComponent({ name: 'DataTable' })
    table.vm.$emit('update:selectedKeys', [1])
    await nextTick()
    listKeys.mockResolvedValue({ items: [], total: 0, pages: 0 })
    await wrapper.get('button[title="Refresh"]').trigger('click')
    await flushPromises()
    expect(table.props('selectedKeys')).toEqual([])
    wrapper.unmount()
  })

  it('shows a hidden column when toggled and persists the preference', async () => {
    const wrapper = await mountView()

    await wrapper.get('button[title="Column Settings"]').trigger('click')
    await getButtonByText(wrapper, 'Rate Limit').trigger('click')
    await nextTick()

    expect(visibleColumnKeys(wrapper)).toContain('rate_limit')
    expect(localStorage.getItem('api-key-hidden-columns')).toBe(
      JSON.stringify(['id', 'last_used_at', 'last_used_ip'])
    )
    expect(localStorage.getItem('api-key-column-settings-version')).toBe('3')
  })

  it('shows the API key ID column when toggled', async () => {
    const wrapper = await mountView()

    await wrapper.get('button[title="Column Settings"]').trigger('click')
    await getButtonByText(wrapper, 'ID').trigger('click')
    await nextTick()

    expect(visibleColumnKeys(wrapper)).toContain('id')
    expect(wrapper.get('[data-test="key-id"]').text()).toBe('#1')
    expect(visibleColumnMeta(wrapper).find((column) => column.key === 'id')?.sortable).toBe(true)
  })

  it('shows the last used IP column when toggled', async () => {
    listKeys.mockResolvedValueOnce({
      items: [{ ...createApiKey(), last_used_ip: '203.0.113.10' }],
      total: 1,
      page: 1,
      page_size: 20,
      pages: 1,
    })
    const wrapper = await mountView()

    await wrapper.get('button[title="Column Settings"]').trigger('click')
    await getButtonByText(wrapper, 'Last Used IP').trigger('click')
    await nextTick()

    expect(visibleColumnKeys(wrapper)).toContain('last_used_ip')
    expect(wrapper.get('[data-test="last-used-ip"]').text()).toBe('203.0.113.10')
  })

  it('restores column preferences from localStorage on mount', async () => {
    localStorage.setItem('api-key-hidden-columns', JSON.stringify(['group', 'created_at']))
    localStorage.setItem('api-key-column-settings-version', '1')

    const wrapper = await mountView()

    expect(visibleColumnKeys(wrapper)).toEqual([
      'name',
      'key',
      'current_concurrency',
      'usage',
      'rate_limit',
      'expires_at',
      'status',
      'last_used_at',
      'actions',
    ])
    expect(localStorage.getItem('api-key-hidden-columns')).toBe(
      JSON.stringify(['group', 'created_at', 'last_used_ip', 'id'])
    )
    expect(localStorage.getItem('api-key-column-settings-version')).toBe('3')
  })

  it('does not include always-visible columns in the toggleable menu', async () => {
    const wrapper = await mountView()

    await wrapper.get('button[title="Column Settings"]').trigger('click')
    await nextTick()

    const columnMenuText = wrapper.text()
    expect(columnMenuText).toContain('API Key')
    expect(columnMenuText).toContain('ID')
    expect(columnMenuText).toContain('Current Concurrency')
    expect(columnMenuText).toContain('Rate Limit')
    expect(columnMenuText).toContain('Last Used IP')
    expect(columnMenuText).not.toContain('Name')
    expect(columnMenuText).not.toContain('Actions')
  })

  it.each([
    [{}, 'No limit', 'Unavailable'],
    [{ concurrency_limit: 5, waiting_count: 0 }, '5', '0'],
    [{ concurrency_limit: 2, waiting_count: 4 }, '2', '4'],
  ] as const)('distinguishes running, limit and queue depth for %j', async (fields, limit, waiting) => {
    listKeys.mockResolvedValueOnce({ items: [{ ...createApiKey(), ...fields }], total: 1, pages: 1 })
    const wrapper = await mountView()
    const cell = wrapper.get('[data-test="current-concurrency"]')
    expect(cell.findAll('dt').map((label) => label.text())).toEqual(['Running', 'Key limit', 'Waiting'])
    expect(cell.findAll('dd').map((value) => value.text())).toEqual(['3', limit, waiting])
  })

  it('marks current concurrency as sortable', async () => {
    const wrapper = await mountView()

    const currentConcurrencyColumn = visibleColumnMeta(wrapper).find(
      (column) => column.key === 'current_concurrency'
    )
    expect(currentConcurrencyColumn?.sortable).toBe(true)
  })

  it.each(['asc', 'desc'] as const)('sorts the production route column in %s order', async (order) => {
    vi.stubEnv('MODE', 'production')
    let wrapper: VueWrapper | undefined
    try {
      wrapper = await mountView()
      expect(visibleColumnKeys(wrapper)).toEqual([
        'name', 'group', 'key', 'status', 'current_concurrency', 'expires_at', 'last_used_at', 'usage', 'actions',
      ])
      expect(wrapper.findComponent({ name: 'DataTable' }).props('selectable')).toBe(true)
      expect(visibleColumnMeta(wrapper).find((column) => column.key === 'group')?.sortable).toBe(true)

      listKeys.mockClear()
      wrapper.findComponent({ name: 'DataTable' }).vm.$emit('sort', 'group', order)
      await flushPromises()

      expect(listKeys).toHaveBeenLastCalledWith(
        1,
        20,
        expect.objectContaining({ sort_by: 'group', sort_order: order }),
        expect.objectContaining({ signal: expect.any(AbortSignal) })
      )
    } finally {
      wrapper?.unmount()
      vi.unstubAllEnvs()
    }
  })

  it.each([
    { key: 'current_concurrency', order: 'asc' },
    { key: 'group', order: 'asc' },
    { key: 'group', order: 'desc' },
  ] as const)('keeps filters and resets pagination and selection when sorting $key $order', async ({ key, order }) => {
    getAvailableGroups.mockResolvedValue([{ id: 42, name: 'OpenAI' }])
    const wrapper = await mountView()

    await wrapper.get('[data-test="page-size-50"]').trigger('click')
    await flushPromises()

    await wrapper.findComponent({ name: 'SearchInput' }).vm.$emit('update:modelValue', 'target')
    await wrapper.findComponent({ name: 'SearchInput' }).vm.$emit('search')
    await flushPromises()

    const selects = wrapper.findAllComponents({ name: 'Select' })
    await selects[0].vm.$emit('update:modelValue', 42)
    await flushPromises()
    await selects[1].vm.$emit('update:modelValue', 'active')
    await flushPromises()

    await wrapper.get('[data-test="page-2"]').trigger('click')
    await flushPromises()
    const table = wrapper.findComponent({ name: 'DataTable' })
    table.vm.$emit('update:selectedKeys', [1])
    await nextTick()
    expect(table.props('selectedKeys')).toEqual([1])
    expect(visibleColumnMeta(wrapper).find((column) => column.key === key)?.sortable).toBe(true)
    listKeys.mockClear()

    table.vm.$emit('sort', key, order)
    await flushPromises()

    expect(table.props('selectedKeys')).toEqual([])
    expect(listKeys).toHaveBeenLastCalledWith(
      1,
      50,
      {
        search: 'target',
        status: 'active',
        group_id: 42,
        sort_by: key,
        sort_order: order,
      },
      expect.objectContaining({ signal: expect.any(AbortSignal) })
    )
  })

  it('creates an API key with primary group plus same-platform auto-route candidates', async () => {
    getAvailableGroups.mockResolvedValue([
      createGroup(10, 'OpenAI A', 'openai'),
      createGroup(11, 'OpenAI B', 'openai'),
      createGroup(12, 'Claude A', 'anthropic'),
    ])
    const wrapper = await mountView({ renderDialog: true })

    await wrapper.get('[data-tour="keys-create-btn"]').trigger('click')
    await nextTick()
    await wrapper.get('[data-tour="key-form-name"]').setValue('auto route key')
    await wrapper.get('input[name="key-provider"][value="openai"]').setValue()
    await wrapper.get('[data-tour="key-form-group"]').setValue('10')
    await nextTick()

    await wrapper.get('[data-test="auto-routing-toggle"]').trigger('click')
    await nextTick()
    const candidates = wrapper.findAll('[data-test="auto-route-candidate"]')
    expect(candidates).toHaveLength(1)
    await candidates[0].trigger('click')

    await wrapper.get('form#key-form').trigger('submit')
    await flushPromises()

    expect(createKeyRequest).toHaveBeenCalledWith(
      'auto route key',
      10,
      undefined,
      [],
      [],
      0,
      undefined,
      { rate_limit_5h: 0, rate_limit_1d: 0, rate_limit_7d: 0 },
      { routing_mode: 'auto', auto_route_group_ids: [11] }
    )
  })

  it.each(['0', '9', '2147483647'])('creates with an explicitly entered concurrency limit of %s', async (value) => {
    getAvailableGroups.mockResolvedValue([createGroup(10, 'Primary')])
    const wrapper = await mountView()
    await wrapper.get('[data-tour="keys-create-btn"]').trigger('click')
    await wrapper.get('[data-tour="key-form-name"]').setValue('limited key')
    await wrapper.get('input[name="key-provider"][value="openai"]').setValue()
    await wrapper.get('[data-tour="key-form-group"]').setValue('10')
    const input = wrapper.get('#key-concurrency-limit')
    await input.setValue('')
    await input.setValue(value)
    await wrapper.get('#key-form').trigger('submit')
    expect(createKeyRequest.mock.calls[0][7]).toMatchObject({ concurrency_limit: Number(value) })
    await flushPromises()
    wrapper.unmount()
  })

  it.each([undefined, '0', '12'])('edits with concurrency input %j', async (value) => {
    listKeys.mockResolvedValueOnce({ items: [{ ...createApiKey(), group_id: 10, concurrency_limit: 8 }], total: 1, pages: 1 })
    const wrapper = await mountView()
    await getButtonByText(wrapper, 'Edit').trigger('click')
    const input = wrapper.get<HTMLInputElement>('#key-concurrency-limit')
    expect(input.element.value).toBe('8')
    if (value !== undefined) await input.setValue(value)
    await wrapper.get('#key-form').trigger('submit')
    expect(updateKeyRequest).toHaveBeenCalledOnce()
    if (value === undefined) expect(updateKeyRequest.mock.calls[0][1]).not.toHaveProperty('concurrency_limit')
    else expect(updateKeyRequest.mock.calls[0][1].concurrency_limit).toBe(Number(value))
    await flushPromises()
    wrapper.unmount()
  })

  it.each(['-1', '0.1', '2147483648', 'null', ''])('blocks invalid input %j and clears the error after correction', async (value) => {
    listKeys.mockResolvedValueOnce({ items: [{ ...createApiKey(), group_id: 10 }], total: 1, pages: 1 })
    const wrapper = await mountView()
    await getButtonByText(wrapper, 'Edit').trigger('click')
    const input = wrapper.get('#key-concurrency-limit')
    await input.setValue(value)
    await input.trigger('blur')
    await wrapper.get('#key-form').trigger('submit')
    expect(input.attributes('aria-invalid')).toBe('true')
    expect(updateKeyRequest).not.toHaveBeenCalled()
    await input.setValue('1')
    expect(input.attributes('aria-invalid')).toBe('false')
    await wrapper.get('#key-form').trigger('submit')
    expect(updateKeyRequest).toHaveBeenCalledWith(1, expect.objectContaining({ concurrency_limit: 1 }))
    await flushPromises()
    wrapper.unmount()
  })

  it('edits an API key and can disable multi-group auto routing', async () => {
    const primaryGroup = createGroup(10, 'OpenAI A', 'openai')
    listKeys.mockResolvedValueOnce({
      items: [{
        ...createApiKey(),
        id: 2,
        name: 'existing key',
        group_id: 10,
        group: primaryGroup,
        routing_mode: 'auto',
        auto_route_group_ids: [11],
      }],
      total: 1,
      page: 1,
      page_size: 20,
      pages: 1,
    })
    getAvailableGroups.mockResolvedValue([
      primaryGroup,
      createGroup(11, 'OpenAI B', 'openai'),
    ])
    const wrapper = await mountView({ renderDialog: true })

    await getButtonByText(wrapper, 'Edit').trigger('click')
    await nextTick()

    const candidates = wrapper.findAll('[data-test="auto-route-candidate"]')
    expect(candidates).toHaveLength(1)
    expect(candidates[0].attributes('aria-pressed')).toBe('true')

    await wrapper.get('[data-test="auto-routing-toggle"]').trigger('click')
    await wrapper.get('form#key-form').trigger('submit')
    await flushPromises()

    expect(updateKeyRequest).toHaveBeenCalledWith(
      2,
      expect.objectContaining({
        group_id: 10,
        routing_mode: 'fixed',
        auto_route_group_ids: [],
      })
    )
  })

  it('configures multi-group routing from the inline group selector', async () => {
    const primaryGroup = createGroup(10, 'OpenAI A', 'openai')
    listKeys.mockResolvedValueOnce({
      items: [{
        ...createApiKey(),
        id: 3,
        name: 'inline key',
        group_id: 10,
        group: primaryGroup,
      }],
      total: 1,
      page: 1,
      page_size: 20,
      pages: 1,
    })
    getAvailableGroups.mockResolvedValue([
      primaryGroup,
      createGroup(11, 'OpenAI B', 'openai'),
      createGroup(12, 'Claude A', 'anthropic'),
    ])
    const wrapper = await mountView()

    await wrapper.get('[data-test="group-selector-trigger"]').trigger('click')
    await nextTick()

    expect(wrapper.findAll('[data-test="quick-primary-group"]')).toHaveLength(3)

    await wrapper.get('[data-test="quick-auto-routing-toggle"]').trigger('click')
    await nextTick()
    const candidates = wrapper.findAll('[data-test="quick-auto-route-candidate"]')
    expect(candidates).toHaveLength(1)
    await candidates[0].trigger('click')

    await wrapper.get('[data-test="quick-group-save"]').trigger('click')
    await flushPromises()

    expect(updateKeyRequest).toHaveBeenCalledWith(3, {
      group_id: 10,
      routing_mode: 'auto',
      auto_route_group_ids: [11],
    })
  })

  it('saves immediately when selecting a primary group from the inline selector', async () => {
    const primaryGroup = createGroup(10, 'OpenAI A', 'openai')
    const nextGroup = createGroup(11, 'OpenAI B', 'openai')
    listKeys.mockResolvedValueOnce({
      items: [{
        ...createApiKey(),
        id: 4,
        name: 'quick group key',
        group_id: 10,
        group: primaryGroup,
      }],
      total: 1,
      page: 1,
      page_size: 20,
      pages: 1,
    })
    getAvailableGroups.mockResolvedValue([primaryGroup, nextGroup])
    const wrapper = await mountView()

    await wrapper.get('[data-test="group-selector-trigger"]').trigger('click')
    await nextTick()
    const primaryOptions = wrapper.findAll('[data-test="quick-primary-group"]')
    expect(primaryOptions).toHaveLength(2)

    await primaryOptions[1].trigger('click')
    await flushPromises()

    expect(updateKeyRequest).toHaveBeenCalledWith(4, {
      group_id: 11,
      routing_mode: 'fixed',
      auto_route_group_ids: [],
    })
    expect(showSuccess).toHaveBeenCalledWith('keys.groupChangedSuccess')
    expect(wrapper.find('[data-test="quick-group-save"]').exists()).toBe(false)
  })

  describe('create provider selection', () => {
    const platforms = ['anthropic', 'openai', 'kimi', 'zhipu', 'deepseek', 'minimax', 'gemini', 'grok', 'antigravity', 'composite', 'opencode_go', 'typesafe']
    const availableGroups = platforms.map((platform, index) => ({
      id: index + 1,
      // Deliberately ambiguous names: classification must follow the platform.
      name: `Shared group ${index + 1}`,
      platform,
      rate_multiplier: 1,
      subscription_type: 'standard',
    }))
    const groupSelect = (wrapper: VueWrapper) => wrapper.findComponent('[data-tour="key-form-group"]')
    const optionIds = (wrapper: VueWrapper) => groupSelect(wrapper).props('options').map((option: { value: number }) => option.value)
    const chooseProvider = (wrapper: VueWrapper, value: string) => wrapper.get(`input[name="key-provider"][value="${value}"]`).setValue()
    const openCreate = async () => {
      const wrapper = await mountView()
      await wrapper.get('[data-tour="keys-create-btn"]').trigger('click')
      return wrapper
    }

    beforeEach(() => {
      getAvailableGroups.mockResolvedValue(availableGroups)
    })

    it('classifies all configured platforms and retains the complete table filter', async () => {
      const wrapper = await openCreate()
      expect(wrapper.findAll('input[name="key-provider"]')).toHaveLength(4)
      expect(optionIds(wrapper)).toEqual([1])
      await chooseProvider(wrapper, 'openai')
      expect(optionIds(wrapper)).toEqual([2])
      await chooseProvider(wrapper, 'domestic')
      expect(optionIds(wrapper)).toEqual([3, 4, 5, 6])
      await chooseProvider(wrapper, 'other')
      expect(optionIds(wrapper)).toEqual([7, 8, 9, 10, 11, 12])
      expect(wrapper.findAllComponents({ name: 'Select' })[0].props('options')).toHaveLength(14)
    })

    it('clears the previous group on provider change and submits only the newly selected group', async () => {
      const wrapper = await openCreate()
      await wrapper.get('[data-tour="key-form-name"]').setValue('My key')
      await groupSelect(wrapper).vm.$emit('update:modelValue', 1)
      await chooseProvider(wrapper, 'domestic')
      expect(groupSelect(wrapper).props('modelValue')).toBeNull()
      await wrapper.get('#key-form').trigger('submit')
      expect(keysAPI.create).not.toHaveBeenCalled()
      expect(showError).toHaveBeenCalledWith('Please select a group')

      await groupSelect(wrapper).vm.$emit('update:modelValue', 5)
      vi.mocked(keysAPI.create).mockResolvedValue({ ...createApiKey(), group_id: 5 })
      await wrapper.get('#key-form').trigger('submit')
      await flushPromises()
      expect(keysAPI.create).toHaveBeenCalledOnce()
      expect(vi.mocked(keysAPI.create).mock.calls[0].slice(0, 2)).toEqual(['My key', 5])
    })

    it('defaults to a provider with available groups and disables empty categories', async () => {
      getAvailableGroups.mockResolvedValue([availableGroups[5]])
      const wrapper = await openCreate()
      expect(wrapper.get<HTMLInputElement>('input[value="domestic"]').element.checked).toBe(true)
      expect(wrapper.get<HTMLInputElement>('input[value="anthropic"]').element.disabled).toBe(true)
      expect(optionIds(wrapper)).toEqual([6])
    })

    it('shows the empty state when no groups are available', async () => {
      getAvailableGroups.mockResolvedValue([])
      const wrapper = await openCreate()
      expect(wrapper.get('[data-tour="key-form-provider"]').text()).toContain('common.noGroupsAvailable')
      expect(optionIds(wrapper)).toEqual([])
      expect(wrapper.findAll<HTMLInputElement>('input[name="key-provider"]').every((input) => input.element.disabled)).toBe(true)
    })

    it('selects an available provider when groups arrive after opening', async () => {
      let resolveGroups!: (value: typeof availableGroups) => void
      getAvailableGroups.mockReturnValue(new Promise((resolve) => { resolveGroups = resolve }))
      const wrapper = await openCreate()
      resolveGroups([availableGroups[1]])
      await flushPromises()
      expect(wrapper.get<HTMLInputElement>('input[value="openai"]').element.checked).toBe(true)
      expect(optionIds(wrapper)).toEqual([2])
    })

    it('resets provider and group when reopening create, and preserves edit options', async () => {
      const wrapper = await openCreate()
      await chooseProvider(wrapper, 'domestic')
      await groupSelect(wrapper).vm.$emit('update:modelValue', 5)
      await wrapper.get('[data-test="close-dialog"]').trigger('click')
      await wrapper.get('[data-tour="keys-create-btn"]').trigger('click')
      expect(optionIds(wrapper)).toEqual([1])
      expect(groupSelect(wrapper).props('modelValue')).toBeNull()
      await wrapper.get('[data-test="close-dialog"]').trigger('click')
      await getButtonByText(wrapper, 'Edit').trigger('click')
      expect(wrapper.find('[data-tour="key-form-provider"]').exists()).toBe(false)
      expect(optionIds(wrapper)).toHaveLength(12)
    })
  })

  describe('usage stats loading', () => {
    it('renders the key list without waiting for slow usage stats', async () => {
      let resolveUsage!: (value: { stats: Record<string, unknown> }) => void
      getDashboardApiKeysUsage.mockReturnValue(new Promise((resolve) => { resolveUsage = resolve }))
      const wrapper = await mountView()

      const table = wrapper.findComponent({ name: 'DataTable' })
      expect(table.props('loading')).toBe(false)
      expect(table.props('data')).toHaveLength(1)
      expect(wrapper.find('[data-test="usage-pending"]').exists()).toBe(true)

      resolveUsage({
        stats: { 1: { api_key_id: 1, today_actual_cost: 0.5, total_actual_cost: 12.25 } },
      })
      await flushPromises()
      expect(wrapper.find('[data-test="usage-pending"]').exists()).toBe(false)
      expect(wrapper.get('[data-test="usage"]').text()).toContain('$12.2500')
    })

    it('stops showing usage placeholders when the usage request fails', async () => {
      const consoleError = vi.spyOn(console, 'error').mockImplementation(() => {})
      getDashboardApiKeysUsage.mockRejectedValue(new Error('timeout'))
      const wrapper = await mountView()

      expect(wrapper.find('[data-test="usage-pending"]').exists()).toBe(false)
      const usage = () => wrapper.get('[data-test="usage"]').text()
      expect(usage()).not.toContain('$')
      expect(usage()).toContain('—')

      getDashboardApiKeysUsage.mockResolvedValueOnce({
        stats: { 1: { api_key_id: 1, today_actual_cost: 0, total_actual_cost: 12 } },
      })
      await wrapper.get('button[title="Refresh"]').trigger('click')
      await flushPromises()
      expect(usage()).toContain('$0.0000')
      expect(usage()).toContain('$12.0000')

      await wrapper.get('button[title="Refresh"]').trigger('click')
      await flushPromises()
      expect(usage()).not.toContain('$')
      consoleError.mockRestore()
    })
  })
})
