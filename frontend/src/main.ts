/**
 * [INPUT]: depends on vue, pinia, App.vue, router, i18n, @/stores/app, @/utils/branding, @/utils/device, @/dev/previewMode, and ./style.css
 * [OUTPUT]: initializes theme class, iOS viewport zoom guard, Vite preload chunk-miss recovery, Pinia/router/i18n, and mounts #app
 * [POS]: sole browser entry module for the frontend SPA
 * [PROTOCOL]: Update this header on change, then check GEMINI.md
 */
import { createApp } from 'vue'
import { createPinia } from 'pinia'
import App from './App.vue'
import router from './router'
import i18n, { initI18n } from './i18n'
import { useAppStore } from '@/stores/app'
import { updateFavicon } from '@/utils/branding'
import { isIOSDevice } from '@/utils/device'
import { installPreviewSession } from '@/dev/previewMode'
import './style.css'

function initIOSViewportZoomFix() {
  // iOS Safari 在输入框字号小于 16px 时聚焦会自动放大页面，且失焦后不会恢复。
  // 限制 maximum-scale 可阻止该行为；iOS 10+ 用户仍可双指手动缩放，不影响可访问性。
  // 仅在 iOS 设备上注入，避免影响 Android Chrome 的手动缩放能力。
  if (!isIOSDevice()) return

  const viewport = document.querySelector('meta[name="viewport"]')
  if (!viewport) return

  const content = viewport.getAttribute('content') || ''
  if (/maximum-scale/i.test(content)) return
  viewport.setAttribute('content', `${content}, maximum-scale=1.0`)
}

function safeGetStorageItem(storage: Storage | undefined, key: string): string | null {
  try {
    return storage?.getItem(key) ?? null
  } catch {
    return null
  }
}

function safeSetStorageItem(storage: Storage | undefined, key: string, value: string): void {
  try {
    storage?.setItem(key, value)
  } catch {
    // Ignore storage quota/security errors in restricted webviews.
  }
}

function initThemeClass() {
  const savedTheme = safeGetStorageItem(window.localStorage, 'theme')
  const shouldUseDark =
    savedTheme === 'dark' ||
    (!savedTheme && window.matchMedia('(prefers-color-scheme: dark)').matches)
  document.documentElement.classList.toggle('dark', shouldUseDark)
}

function initVitePreloadErrorRecovery() {
  // 热升级/滚动发版后，已打开的旧标签页按需加载已被新版本替换的静态资源时，
  // 后端对缺失的 /assets/* 返回 404 + no-store，此处与 router.onError 共享
  // 10 秒防死循环保护，自动刷新一次拉取最新 index.html。
  window.addEventListener('vite:preloadError', (event) => {
    const reloadKey = 'chunk_reload_attempted'
    const lastReload = safeGetStorageItem(window.sessionStorage, reloadKey)
    const now = Date.now()
    if (!lastReload || now - parseInt(lastReload, 10) > 10000) {
      event.preventDefault()
      safeSetStorageItem(window.sessionStorage, reloadKey, now.toString())
      window.location.reload()
    }
  })
}

async function bootstrap() {
  // Local-only demo session for visual QA when the backend is not running.
  installPreviewSession()

  // Apply theme class globally before app mount to keep all routes consistent.
  initThemeClass()
  initIOSViewportZoomFix()
  initVitePreloadErrorRecovery()

  const app = createApp(App)
  const pinia = createPinia()
  app.use(pinia)

  // Initialize settings from injected config BEFORE mounting (prevents flash)
  // This must happen after pinia is installed but before router and i18n
  const appStore = useAppStore()
  appStore.initFromInjectedConfig()

  updateFavicon(appStore.siteLogo)

  await initI18n()

  app.use(router)
  app.use(i18n)

  // 等待路由器完成初始导航后再挂载，避免竞态条件导致的空白渲染
  await router.isReady()
  app.mount('#app')
}

bootstrap()
