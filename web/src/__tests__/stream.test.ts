import { describe, expect, it } from 'vitest'
import { parseStream } from '../stream'

describe('parseStream', () => {
  const tests: { name: string; raw: string; want: ReturnType<typeof parseStream> }[] = [
    { name: 'nothing yet', raw: '', want: {} },
    { name: 'a field half written', raw: '{"sms": {"text": "Merhaba {{ first', want: { sms: { text: 'Merhaba {{ first' } } },
    { name: 'escapes are read', raw: '{"email": {"subject": "\\"Sepet\\"", "body": "Bir.\\n\\nİki \\u00e7', want: { email: { subject: '"Sepet"', body: 'Bir.\n\nİki ç' } } },
    { name: 'an escape split across chunks waits', raw: '{"sms": {"text": "a\\', want: { sms: { text: 'a' } } },
    {
      name: 'both channels, finished',
      raw: '```json\n{"sms":{"text":"Hi {{ link }}"},"email":{"subject":"S","button":"Go"}}\n```',
      want: { sms: { text: 'Hi {{ link }}' }, email: { subject: 'S', button: 'Go' } },
    },
    { name: 'a retry starts over', raw: '{"sms":{"text":"too long"}}{"sms":{"text":"sho', want: { sms: { text: 'sho' } } },
    { name: 'prose before the object is skipped', raw: 'Here is the content: {"sms":{"text":"x"}}', want: { sms: { text: 'x' } } },
  ]
  for (const tt of tests) {
    it(tt.name, () => expect(parseStream(tt.raw)).toEqual(tt.want))
  }
})
