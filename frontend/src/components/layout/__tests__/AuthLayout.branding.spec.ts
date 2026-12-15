import { mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import AuthLayout from '../AuthLayout.vue'

const { appStore } = vi.hoisted(() => ({
  appStore: {
    siteName: '',
    siteLogo: '',
    cachedPublicSettings: null,
    publicSettingsLoaded: false,
    fetchPublicSettings: vi.fn(),
  },
}))

vi.mock('@/stores', () => ({ useAppStore: () => appStore }))
vi.mock('@/components/common/LocaleSwitcher.vue', () => ({
  default: { template: '<div />' },
}))

describe('AuthLayout branding', () => {
  it('shows Xiaoming branding when settings are unavailable', () => {
    const wrapper = mount(AuthLayout, { slots: { default: 'content' } })

    expect(wrapper.text()).toContain('小明 API')
    expect(wrapper.findAll('img').every((image) => image.attributes('src') === '/xiaoming-logo.svg')).toBe(true)
  })
})
