/** Fields of each channel, as far as the streamed content has written them. */
export type StreamedFields = Record<string, Record<string, string>>

const escapes: Record<string, string> = { n: '\n', t: '\t', r: '', b: '', f: '', '"': '"', '\\': '\\', '/': '/' }

/**
 * Reads the AI's streamed content reply ({"sms": {"text": "…"}, "email": {…}}) while it is still
 * arriving and returns the text of each field written so far, unescaped. Anything before the first
 * object is skipped, and a new top-level object (a retry after a failed check) starts over, so only
 * the latest attempt shows.
 */
export function parseStream(raw: string): StreamedFields {
  let out: StreamedFields = {}
  const path: string[] = [] // keys of the open objects
  let depth = 0
  let inString = false
  let isKey = false
  let buf = ''
  let key = ''
  for (let i = 0; i < raw.length; i++) {
    const c = raw[i]!
    if (inString) {
      if (c === '\\') {
        const next = raw[i + 1]
        if (next === undefined) break // the escape continues in the next chunk
        if (next === 'u') {
          const hex = raw.slice(i + 2, i + 6)
          if (hex.length < 4) break
          buf += String.fromCharCode(parseInt(hex, 16))
          i += 5
        } else {
          buf += escapes[next] ?? next
          i++
        }
      } else if (c === '"') {
        inString = false
        if (isKey) key = buf
        else if (depth === 2) (out[path[0]!] ??= {})[key] = buf
      } else {
        buf += c
      }
      if (inString && !isKey && depth === 2 && path[0]) (out[path[0]] ??= {})[key] = buf
      continue
    }
    switch (c) {
      case '{':
        if (depth === 0) out = {} // a new attempt
        else path.push(key)
        depth++
        isKey = true
        break
      case '}':
        depth = Math.max(0, depth - 1)
        if (depth > 0) path.pop()
        break
      case ':':
        isKey = false
        break
      case ',':
        isKey = true
        break
      case '"':
        if (depth === 0) break
        inString = true
        buf = ''
        break
    }
  }
  return out
}
