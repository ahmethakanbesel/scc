import { describe, expect, it } from 'vitest'
import type { Plan, Reach } from '../api/client'
import { i18n, setLocale } from '../i18n'
import { channelsText, fallbackReach } from '../plan'

const plan = (channels: Plan['channels'], channel_mode?: Plan['channel_mode']): Plan => ({
  name: 'c', segment: { op: 'and', conditions: [] }, channels, channel_mode, variants: [], tone: '', campaign_vars: {}, assumptions: [], unsupported: [],
})
const reach: Reach = { total: 1000, sms: 125, email: 420, both: 120, by_language: {}, samples: [], as_of: '2026-12-01T10:00:00Z' }

describe('channelsText', () => {
  const tests: { name: string; locale: 'en' | 'tr'; plan: Plan; want: string }[] = [
    { name: 'independent channels', locale: 'en', plan: plan(['sms', 'email'], 'all'), want: 'SMS, Email' },
    { name: 'a plan saved before channel_mode', locale: 'en', plan: plan(['sms', 'email']), want: 'SMS, Email' },
    { name: 'fallback in order', locale: 'en', plan: plan(['email', 'sms'], 'first_available'), want: 'Email, otherwise SMS' },
    { name: 'fallback in Turkish', locale: 'tr', plan: plan(['sms', 'email'], 'first_available'), want: 'SMS, yoksa E-posta' },
    { name: 'fallback with one channel', locale: 'en', plan: plan(['sms'], 'first_available'), want: 'SMS' },
  ]
  for (const tt of tests) {
    it(tt.name, () => {
      setLocale(tt.locale)
      expect(channelsText(tt.plan, i18n.global.t)).toBe(tt.want)
    })
  }
})

describe('fallbackReach', () => {
  const tests: { name: string; plan: Plan; want: ReturnType<typeof fallbackReach> }[] = [
    { name: 'no fallback', plan: plan(['sms', 'email'], 'all'), want: null },
    { name: 'SMS first', plan: plan(['sms', 'email'], 'first_available'), want: { first: 'sms', second: 'email', onFirst: 125, onSecond: 300, none: 575 } },
    { name: 'email first', plan: plan(['email', 'sms'], 'first_available'), want: { first: 'email', second: 'sms', onFirst: 420, onSecond: 5, none: 575 } },
  ]
  for (const tt of tests) {
    it(tt.name, () => expect(fallbackReach(tt.plan, reach)).toEqual(tt.want))
  }
})
