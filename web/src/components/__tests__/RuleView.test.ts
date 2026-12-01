import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import { i18n, setLocale } from '../../i18n'
import RuleView from '../RuleView.vue'

describe('RuleView', () => {
  const tests: { name: string; locale: 'en' | 'tr'; condition: Record<string, unknown>; want: string; absent: string }[] = [
    {
      name: 'a total limited to a window names the window',
      locale: 'en',
      condition: { field: 'total_spent', operator: 'gte', value: 250, within: { amount: 1, unit: 'month' } },
      want: 'in the last 1 month',
      absent: '{window}',
    },
    {
      name: 'the window is translated',
      locale: 'tr',
      condition: { field: 'total_orders', operator: 'gte', value: 2, within: { amount: 30, unit: 'day' } },
      want: 'son 30 gün içinde',
      absent: 'rule.within',
    },
    {
      name: 'a total without a window says nothing about one',
      locale: 'en',
      condition: { field: 'total_spent', operator: 'gte', value: 250 },
      want: 'Total spent',
      absent: 'in the last',
    },
  ]
  for (const tt of tests) {
    it(tt.name, () => {
      setLocale(tt.locale)
      const w = mount(RuleView, { props: { rule: { op: 'and', conditions: [tt.condition] } }, global: { plugins: [i18n] } })
      expect(w.text()).toContain(tt.want)
      expect(w.text()).not.toContain(tt.absent)
    })
  }
})
