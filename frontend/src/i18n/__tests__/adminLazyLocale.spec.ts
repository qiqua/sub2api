import { describe, expect, it } from 'vitest'
import en from '../locales/en'
import zh from '../locales/zh'
import enCore from '../locales/en/core'
import zhCore from '../locales/zh/core'
import { ensureAdminLocaleMessages, i18n, loadLocaleMessages } from '../index'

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
})
