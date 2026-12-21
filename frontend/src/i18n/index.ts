/**
 * [INPUT]: depends on vue-i18n, ./locales/{en,zh}/core, and ./locales/{en,zh}/adminLazy
 * [OUTPUT]: exports i18n, initI18n, loadLocaleMessages, ensureAdminLocaleMessages, setLocale, onLocaleChanged, getLocale, and availableLocales
 * [POS]: global i18n runtime loading core messages on boot, merging admin messages on demand, and notifying registered locale listeners
 * [PROTOCOL]: Update this header on change, then check GEMINI.md
 */
import { createI18n } from 'vue-i18n'

type LocaleCode = 'en' | 'zh'

type LocaleMessages = Record<string, any>

const LOCALE_KEY = 'sub2api_locale'
const DEFAULT_LOCALE: LocaleCode = 'en'

const coreLocaleLoaders: Record<LocaleCode, () => Promise<{ default: LocaleMessages }>> = {
  en: () => import('./locales/en/core'),
  zh: () => import('./locales/zh/core')
}

const adminLocaleLoaders: Record<LocaleCode, () => Promise<{ default: LocaleMessages }>> = {
  en: () => import('./locales/en/adminLazy'),
  zh: () => import('./locales/zh/adminLazy')
}

function isLocaleCode(value: string): value is LocaleCode {
  return value === 'en' || value === 'zh'
}

function safeGetStorage(key: string): string | null {
  try {
    return typeof localStorage !== 'undefined' ? localStorage.getItem(key) : null
  } catch {
    return null
  }
}

function safeSetStorage(key: string, value: string): void {
  try {
    if (typeof localStorage !== 'undefined') {
      localStorage.setItem(key, value)
    }
  } catch {
    // Ignore storage quota or sandbox restrictions
  }
}

function getDefaultLocale(): LocaleCode {
  const saved = safeGetStorage(LOCALE_KEY)
  if (saved && isLocaleCode(saved)) {
    return saved
  }

  const browserLang = navigator.language.toLowerCase()
  if (browserLang.startsWith('zh')) {
    return 'zh'
  }

  return DEFAULT_LOCALE
}

export const i18n = createI18n({
  legacy: false,
  locale: getDefaultLocale(),
  fallbackLocale: DEFAULT_LOCALE,
  messages: {},
  // 禁用 HTML 消息警告 - 引导步骤使用富文本内容（driver.js 支持 HTML）
  // 这些内容是内部定义的，不存在 XSS 风险
  warnHtmlMessage: false
})

const loadedLocales = new Set<LocaleCode>()
const loadedAdminLocales = new Set<LocaleCode>()
const localeChangeListeners = new Set<(locale: LocaleCode) => void>()
let adminScopeActive = false

export function onLocaleChanged(listener: (locale: LocaleCode) => void): () => void {
  localeChangeListeners.add(listener)
  return () => {
    localeChangeListeners.delete(listener)
  }
}

export async function loadLocaleMessages(locale: LocaleCode): Promise<void> {
  if (loadedLocales.has(locale)) {
    return
  }

  const loader = coreLocaleLoaders[locale]
  const module = await loader()
  i18n.global.setLocaleMessage(locale, module.default)
  loadedLocales.add(locale)
}

export async function ensureAdminLocaleMessages(locale: LocaleCode = getLocale()): Promise<void> {
  adminScopeActive = true
  await loadLocaleMessages(locale)
  if (loadedAdminLocales.has(locale)) {
    return
  }

  const loader = adminLocaleLoaders[locale]
  const module = await loader()
  i18n.global.mergeLocaleMessage(locale, module.default)
  loadedAdminLocales.add(locale)
}

export async function initI18n(): Promise<void> {
  const current = getLocale()
  await loadLocaleMessages(current)
  document.documentElement.setAttribute('lang', current)
}

export async function setLocale(locale: string): Promise<void> {
  if (!isLocaleCode(locale)) {
    return
  }

  await loadLocaleMessages(locale)
  if (adminScopeActive || window.location.pathname.startsWith('/admin')) {
    await ensureAdminLocaleMessages(locale)
  }
  i18n.global.locale.value = locale
  safeSetStorage(LOCALE_KEY, locale)
  document.documentElement.setAttribute('lang', locale)

  // 触发语言切换回调（由路由层同步更新浏览器页签标题，避免反向动态依赖）
  for (const listener of localeChangeListeners) {
    listener(locale)
  }
}

export function getLocale(): LocaleCode {
  const current = i18n.global.locale.value
  return isLocaleCode(current) ? current : DEFAULT_LOCALE
}

export const availableLocales = [
  { code: 'en', name: 'English', flag: '🇺🇸' },
  { code: 'zh', name: '中文', flag: '🇨🇳' }
] as const

export default i18n
