import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import { createI18n } from 'vue-i18n'
import type { Message } from '../../api/client'
import en from '../../i18n/locales/en.json'
import tr from '../../i18n/locales/tr.json'
import FailedRecipients from '../FailedRecipients.vue'

const stubs = {
  UButton: { props: ['label', 'disabled'], emits: ['click'], template: '<button :disabled="disabled" @click="$emit(\'click\')">{{ label }}</button>' },
  UCheckbox: { props: ['modelValue'], emits: ['update:modelValue'], template: '<input type="checkbox" :checked="modelValue" @change="$emit(\'update:modelValue\', !modelValue)" />' },
  StatusBadge: { props: ['value'], template: '<span>{{ value }}</span>' },
}

const msg = (id: string, status: string): Message => ({
  id, status, customer_id: 1, channel: 'sms', language: 'tr', variant: 'A', attempts: 1, updated_at: '2026-12-01T09:00:00Z',
})
// Undelivered first, as the api lists by id.
const messages = [msg('u1', 'undelivered'), msg('f1', 'failed'), msg('u2', 'undelivered'), msg('d1', 'dead')]

function render(props: Partial<{ messages: Message[]; retryable: number; canRetry: boolean; busy: boolean }> = {}, locale: 'en' | 'tr' = 'en') {
  const i18n = createI18n({ legacy: false, locale, messages: { tr, en }, numberFormats: { en: { integer: {} }, tr: { integer: {} } } })
  return mount(FailedRecipients, {
    props: { messages, retryable: 2, canRetry: true, busy: false, exportHref: '/export', ...props },
    global: { plugins: [i18n], stubs },
  })
}

describe('FailedRecipients', () => {
  it('lists retryable messages first and undelivered ones under an explanation, without checkboxes', () => {
    const w = render()
    const groups = w.findAll('tbody')
    expect(groups.map((g) => g.attributes('data-test'))).toEqual(['can_retry', 'not_delivered'])
    expect(groups[0].findAll('input[type=checkbox]')).toHaveLength(2)
    expect(groups[1].findAll('input[type=checkbox]')).toHaveLength(0)
    expect(groups[1].text()).toContain(en.live.not_delivered_note)
  })

  it.each([
    { name: 'retries everything retryable without a selection', retryable: 37, busy: false, enabled: true },
    { name: 'disables retry all when nothing can be retried', retryable: 0, busy: false, enabled: false },
    { name: 'disables retry all while a retry runs', retryable: 37, busy: true, enabled: false },
  ])('$name', async ({ retryable, busy, enabled }) => {
    const w = render({ retryable, busy })
    const all = w.find('[data-test=retry-all]')
    expect(all.text()).toBe(`Retry all failed (${retryable})`)
    expect(all.attributes('disabled')).toBe(enabled ? undefined : '')
    expect(w.find('[data-test=retry-selected]').exists()).toBe(false)
    await all.trigger('click')
    expect(w.emitted('retry')).toEqual(enabled ? [['all']] : undefined)
  })

  it('retries the selected messages and drops retried ones from the selection', async () => {
    const w = render()
    const boxes = w.find('[data-test=can_retry]').findAll('input[type=checkbox]')
    await boxes[0].trigger('change')
    await boxes[1].trigger('change')
    await w.find('[data-test=retry-selected]').trigger('click')
    expect(w.emitted('retry')).toEqual([[['f1', 'd1']]])

    await w.setProps({ messages: [msg('u1', 'undelivered'), msg('d1', 'dead')] })
    expect(w.find('[data-test=retry-selected]').text()).toBe('Retry selected (1)')
  })

  it('hides retry controls from users who may not retry', () => {
    const w = render({ canRetry: false })
    expect(w.find('[data-test=retry-all]').exists()).toBe(false)
    expect(w.findAll('input[type=checkbox]')).toHaveLength(0)
  })

  it('translates the new texts in Turkish', () => {
    const w = render({}, 'tr')
    expect(w.find('[data-test=retry-all]').text()).toBe('Başarısızları tekrar dene (2)')
    expect(w.text()).toContain(tr.live.not_delivered_note)
  })
})
