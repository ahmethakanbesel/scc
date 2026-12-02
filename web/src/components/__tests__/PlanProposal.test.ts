import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import type { Plan } from '../../api/client'
import { i18n, setLocale } from '../../i18n'
import PlanProposal from '../PlanProposal.vue'

const base: Plan = {
  name: 'Cart',
  segment: { op: 'and', conditions: [{ field: 'city', operator: 'eq', value: 'İstanbul' }] },
  channels: ['sms'],
  variants: [{ key: 'A', angle: 'urgency', weight: 100 }],
  tone: 'friendly',
  campaign_vars: { discount: 30 },
  assumptions: [],
  unsupported: [],
}

function render(after: Plan) {
  setLocale('en')
  return mount(PlanProposal, {
    props: { before: base, after, changes: ['changed'], reachBefore: null, reachAfter: null, busy: false },
    global: { plugins: [i18n], stubs: { UIcon: true, UButton: true, USkeleton: true } },
  })
}

describe('PlanProposal', () => {
  const tests: { name: string; after: Plan; effect: string; rows: string[] }[] = [
    { name: 'segment only keeps content', after: { ...base, segment: { op: 'and', conditions: [] } }, effect: 'keeps the written content as it is', rows: [] },
    { name: 'new discount makes all content out of date', after: { ...base, campaign_vars: { discount: 40 } }, effect: 'marks all content out of date', rows: ['Discount'] },
    { name: 'new angle affects its variant', after: { ...base, variants: [{ key: 'A', angle: 'loyalty', weight: 100 }] }, effect: 'variants with a new angle', rows: ['Variants'] },
    {
      name: 'new variant needs writing',
      after: { ...base, variants: [{ key: 'A', angle: 'urgency', weight: 50 }, { key: 'B', angle: 'loyalty', weight: 50 }] },
      effect: 'new variants or channels still need writing',
      rows: ['Variants'],
    },
    {
      name: 'switching to a channel fallback shows as a channel change',
      after: { ...base, channels: ['sms', 'email'], channel_mode: 'first_available' },
      effect: 'new variants or channels still need writing',
      rows: ['Channels'],
    },
  ]
  for (const tt of tests) {
    it(tt.name, () => {
      const w = render(tt.after)
      expect(w.text()).toContain(tt.effect)
      expect(w.findAll('tbody th').map((th) => th.text())).toEqual(tt.rows)
    })
  }
})
