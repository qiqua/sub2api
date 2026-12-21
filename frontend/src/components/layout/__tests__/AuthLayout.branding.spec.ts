import { mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import AuthLayout from '../AuthLayout.vue'

const originalMatchMedia = window.matchMedia
beforeEach(() => {
  Object.defineProperty(window, 'matchMedia', {
    writable: true,
    configurable: true,
    value: vi.fn().mockImplementation((query: string) => ({
      matches: false,
      media: query,
      onchange: null,
      addListener: vi.fn(),
      removeListener: vi.fn(),
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
      dispatchEvent: vi.fn()
    }))
  })
})

afterEach(() => {
  Object.defineProperty(window, 'matchMedia', {
    writable: true,
    configurable: true,
    value: originalMatchMedia
  })
})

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

describe('AuthLayout branding and orbital stage controls', () => {
  it('shows Xiaoming branding when settings are unavailable', () => {
    const wrapper = mount(AuthLayout, { slots: { default: 'content' } })

    expect(wrapper.text()).toContain('小明 API')
    expect(wrapper.findAll('img').every((image) => image.attributes('src') === '/xiaoming-logo.svg')).toBe(true)
  })

  it('switches orbital camera scenes and toggles motion, HUD, and immersive view', async () => {
    const wrapper = mount(AuthLayout, { slots: { default: 'login-slot' } })

    expect(wrapper.text()).toContain('CAM 01 // EXTERIOR TRACKING')

    const sceneButtons = wrapper.findAll('.orbital-view-btn')
    expect(sceneButtons).toHaveLength(3)

    await sceneButtons[2].trigger('click')
    expect(wrapper.text()).toContain('CAM 03 // PRESSURIZED CORE BAY')

    const hudBtn = wrapper.get('[data-testid="orbital-hud-toggle"]')
    expect(hudBtn.attributes('aria-pressed')).toBe('false')
    await hudBtn.trigger('click')
    expect(hudBtn.attributes('aria-pressed')).toBe('true')

    const motionBtn = wrapper.get('[data-testid="orbital-motion-toggle"]')
    expect(motionBtn.attributes('aria-pressed')).toBe('false')
    await motionBtn.trigger('click')
    expect(motionBtn.attributes('aria-pressed')).toBe('true')

    const immersiveBtn = wrapper.get('[data-testid="orbital-immersive-toggle"]')
    expect(immersiveBtn.attributes('aria-pressed')).toBe('false')
    await immersiveBtn.trigger('click')
    expect(immersiveBtn.attributes('aria-pressed')).toBe('true')
    expect(wrapper.classes()).toContain('is-immersive')
  })
})
