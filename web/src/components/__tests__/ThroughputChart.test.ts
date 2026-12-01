import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import { createI18n } from 'vue-i18n'
import { datetimeFormats, numberFormats } from '../../i18n'
import en from '../../i18n/locales/en.json'
import tr from '../../i18n/locales/tr.json'
import ThroughputChart from '../ThroughputChart.vue'

const at = (s: number) => new Date(Date.UTC(2026, 11, 1, 9, 12, s)).toISOString()

function render(points: { at: string; channel: string; sent: number }[], live: boolean) {
  const i18n = createI18n({ legacy: false, locale: 'en', messages: { tr, en }, numberFormats: numberFormats as any, datetimeFormats: datetimeFormats as any })
  return mount(ThroughputChart, { props: { points, channels: ['sms', 'email'], live }, global: { plugins: [i18n] } })
}

// Each path segment is one second, so the command count is the number of seconds drawn.
const seconds = (d: string) => (d.match(/[ML]/g) ?? []).length

describe('ThroughputChart', () => {
  const cases = [
    {
      name: 'draws only from the first send to the last, with gaps as zero',
      points: [{ at: at(10), channel: 'sms', sent: 80 }, { at: at(14), channel: 'email', sent: 90 }],
      live: true,
      want: { sms: 5, email: 5 },
    },
    {
      name: 'a finished send draws the same seconds',
      points: [{ at: at(0), channel: 'sms', sent: 3 }, { at: at(2), channel: 'sms', sent: 4 }],
      live: false,
      want: { sms: 3, email: 3 },
    },
  ]
  for (const c of cases) {
    it(c.name, () => {
      const paths = render(c.points, c.live).findAll('path').map((p) => seconds(p.attributes('d') ?? ''))
      expect(paths).toEqual([c.want.sms, c.want.email])
    })
  }

  it('shows each channel peak in the legend', () => {
    const w = render([{ at: at(0), channel: 'sms', sent: 86 }, { at: at(1), channel: 'email', sent: 92 }], false)
    expect(w.find('figcaption').text()).toContain('peak 86/s')
    expect(w.find('figcaption').text()).toContain('peak 92/s')
  })
})
