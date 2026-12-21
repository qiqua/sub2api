/**
 * [INPUT]: depends on vitest, ../locales/{en,zh}, ../locales/{en,zh}/core, and ../index
 * [OUTPUT]: verifies domain-split locale loading (core + adminLazy) and onLocaleChanged listener lifecycle
 * [POS]: unit test suite in src/i18n/__tests__ guarding bundle-split i18n runtime contracts
 * [PROTOCOL]: Update this header on change, then check GEMINI.md
 */
import { describe, expect, it, vi } from 'vitest'
import en from '../locales/en'
import zh from '../locales/zh'
import enCore from '../locales/en/core'
import zhCore from '../locales/zh/core'
import { ensureAdminLocaleMessages, i18n, loadLocaleMessages, onLocaleChanged, setLocale } from '../index'

describe('domain-split locale loading', () => {
  it('loads compact core messages first and merges adminLazy to match the full dictionary', async () => {
    await loadLocaleMessages('en')
    expect(i18n.global.getLocaleMessage('en')).toEqual(enCore)
    expect((enCore.admin as Record<string, unknown>).accounts).toBeUndefined()

    await ensureAdminLocaleMessages('en')
    expect(i18n.global.getLocaleMessage('en')).toEqual(en)

    await loadLocaleMessages('zh')
    expect(i18n.global.getLocaleMessage('zh')).toEqual(zhCore)
    await ensureAdminLocaleMessages('zh')
    expect(i18n.global.getLocaleMessage('zh')).toEqual(zh)
  })

  it('notifies registered locale listeners on setLocale and supports unsubscribe', async () => {
    const listener = vi.fn()
    const unsubscribe = onLocaleChanged(listener)

    await setLocale('zh')
    expect(listener).toHaveBeenCalledWith('zh')

    unsubscribe()
    await setLocale('en')
    expect(listener).toHaveBeenCalledTimes(1)
  })
})
