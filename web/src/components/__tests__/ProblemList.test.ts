import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import { createI18n } from 'vue-i18n'
import en from '../../i18n/locales/en.json'
import tr from '../../i18n/locales/tr.json'
import ProblemList from '../ProblemList.vue'

function render(locale: 'tr' | 'en', problems: { path: string; code: string; params?: Record<string, unknown> }[]) {
  const i18n = createI18n({ legacy: false, locale, messages: { tr, en } })
  return mount(ProblemList, { props: { problems }, global: { plugins: [i18n], stubs: { UIcon: true } } })
}

describe('ProblemList', () => {
  it('translates problem codes with their params, never server text', () => {
    const w = render('tr', [{ path: '/sms/text', code: 'too_long', params: { length: 170, limit: 129 } }])
    expect(w.text()).toContain('170 karakter')
    expect(w.text()).toContain('sınır 129')
  })

  it('falls back to a generic message for unknown codes', () => {
    const w = render('en', [{ path: '', code: 'brand_new_code' }])
    expect(w.text()).toContain('Check failed (brand_new_code).')
  })

  it('explains the Turkish suffix rule in both languages', () => {
    for (const locale of ['tr', 'en'] as const) {
      const w = render(locale, [{ path: '/sms/text', code: 'suffix_after_placeholder', params: { variable: 'city' } }])
      expect(w.text()).toContain('city')
    }
  })

  it.each([
    { code: 'campaign_value_missing', params: { variable: 'coupon_code' }, shows: 'coupon_code' },
    { code: 'url_not_allowed', params: { value: 'kampanya-dogrula.example/giris' }, shows: 'kampanya-dogrula.example/giris' },
    { code: 'email_address_not_allowed', params: { value: 'destek@kampanya.com' }, shows: 'destek@kampanya.com' },
    { code: 'phone_number_not_allowed', params: { value: '0850 123 45 67' }, shows: '0850 123 45 67' },
  ])('translates $code in both languages', ({ code, params, shows }) => {
    for (const locale of ['tr', 'en'] as const) {
      const w = render(locale, [{ path: '/sms/text', code, params }])
      expect(w.text()).toContain(shows)
      expect(w.text()).not.toContain('Check failed')
      expect(w.text()).not.toContain('Kontrol')
    }
  })
})
