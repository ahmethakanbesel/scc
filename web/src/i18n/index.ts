import { en as uiEn, tr as uiTr } from '@nuxt/ui/locale'
import { createI18n } from 'vue-i18n'
import en from './locales/en.json'
import tr from './locales/tr.json'

export type Locale = 'tr' | 'en'

// Nuxt UI's own texts (sidebar toggle, close buttons, empty states) follow the app's locale.
export const uiLocales = { tr: uiTr, en: uiEn }

export const numberFormats = {
  tr: { integer: { maximumFractionDigits: 0 }, percent: { style: 'percent', maximumFractionDigits: 1 } },
  en: { integer: { maximumFractionDigits: 0 }, percent: { style: 'percent', maximumFractionDigits: 1 } },
} as const

// Times show in the brand's time zone (its settings); until those are read, the seeded default.
const formatsIn = (timeZone: string) => ({
  short: { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit', timeZone, timeZoneName: 'short' },
  time: { hour: '2-digit', minute: '2-digit', second: '2-digit', timeZone },
  clock: { hour: '2-digit', minute: '2-digit', second: '2-digit', timeZone, timeZoneName: 'short' },
}) as const

export const datetimeFormats = { tr: formatsIn('Europe/Istanbul'), en: formatsIn('Europe/Istanbul') }

export const i18n = createI18n({
  legacy: false,
  locale: (localStorage.getItem('scc_locale') as Locale) ?? 'tr',
  fallbackLocale: 'en',
  messages: { tr, en },
  numberFormats: numberFormats as any,
  datetimeFormats: datetimeFormats as any,
})

/** Shows times in timeZone from now on (the brand's setting). An unknown zone keeps the current one. */
export function setTimeZone(timeZone: string) {
  try {
    new Intl.DateTimeFormat('en', { timeZone })
  } catch {
    return
  }
  for (const l of ['tr', 'en'] as const) i18n.global.setDateTimeFormat(l, formatsIn(timeZone) as any)
}

export function setLocale(l: Locale) {
  i18n.global.locale.value = l
  localStorage.setItem('scc_locale', l)
  document.documentElement.lang = l
}
