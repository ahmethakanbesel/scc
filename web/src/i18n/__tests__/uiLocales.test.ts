import { describe, expect, it } from 'vitest'
import { uiLocales } from '..'
import en from '../locales/en.json'
import tr from '../locales/tr.json'

describe('uiLocales', () => {
  // Nuxt UI's texts were left in English whatever the app's language (FEATURES.md, F18).
  it.each([
    { locale: 'tr' as const, code: 'tr', sidebar: 'Kenar çubuğunu aç' },
    { locale: 'en' as const, code: 'en', sidebar: 'Open sidebar' },
  ])('gives Nuxt UI the $locale texts', ({ locale, code, sidebar }) => {
    expect(uiLocales[locale].code).toBe(code)
    expect(uiLocales[locale].messages.dashboardSidebarToggle.open).toBe(sidebar)
  })

  it('covers every app locale', () => {
    expect(Object.keys(uiLocales).sort()).toEqual(Object.keys({ en, tr }).sort())
  })
})
