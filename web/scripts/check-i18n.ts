// Fails when the TR and EN catalogs don't have the same keys (DECISIONS.md, 33).
import en from '../src/i18n/locales/en.json'
import tr from '../src/i18n/locales/tr.json'

function keys(o: Record<string, unknown>, prefix = ''): string[] {
  return Object.entries(o).flatMap(([k, v]) =>
    v && typeof v === 'object' ? keys(v as Record<string, unknown>, `${prefix}${k}.`) : [`${prefix}${k}`],
  )
}
const a = new Set(keys(en))
const b = new Set(keys(tr))
const missingTr = [...a].filter((k) => !b.has(k))
const missingEn = [...b].filter((k) => !a.has(k))
if (missingTr.length || missingEn.length) {
  console.error('missing in tr.json:', missingTr, '\nmissing in en.json:', missingEn)
  process.exit(1)
}
console.log(`i18n catalogs match (${a.size} keys)`)
