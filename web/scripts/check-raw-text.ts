// Fails when a component template contains text that isn't translated (DECISIONS.md, 33): text nodes
// and static user-facing attributes must come from the message catalogs through t().
import { readdirSync, readFileSync, statSync } from 'node:fs'
import { join, relative } from 'node:path'
import { parse } from 'vue/compiler-sfc'

// Attributes that people read or that screen readers announce.
const textAttrs = new Set(['label', 'title', 'placeholder', 'aria-label', 'alt', 'description', 'description-text', 'text'])
// Letters are text; digits, punctuation and symbols such as "·", "—" or "%" are not.
const letters = /\p{L}/u

type Node = { type: number; content?: string; children?: Node[]; props?: Node[]; name?: string; value?: { content: string }; loc: { start: { line: number } } }
const ELEMENT = 1
const TEXT = 2
const ATTRIBUTE = 6

function files(dir: string): string[] {
  return readdirSync(dir).flatMap((f) => {
    const p = join(dir, f)
    if (statSync(p).isDirectory()) return f === '__tests__' ? [] : files(p)
    return p.endsWith('.vue') ? [p] : []
  })
}

const root = join(import.meta.dir, '..')
const problems: string[] = []
for (const file of files(join(root, 'src'))) {
  const { descriptor } = parse(readFileSync(file, 'utf8'), { filename: file })
  const walk = (n: Node) => {
    if (n.type === TEXT && letters.test(n.content ?? '')) problems.push(`${relative(root, file)}:${n.loc.start.line}: text "${n.content!.trim()}"`)
    if (n.type === ELEMENT) {
      for (const p of n.props ?? []) {
        if (p.type === ATTRIBUTE && textAttrs.has(p.name ?? '') && letters.test(p.value?.content ?? '')) {
          problems.push(`${relative(root, file)}:${p.loc.start.line}: ${p.name}="${p.value!.content}"`)
        }
      }
    }
    n.children?.forEach(walk)
  }
  if (descriptor.template?.ast) walk(descriptor.template.ast as unknown as Node)
}
if (problems.length) {
  console.error(`untranslated text in templates; use t() with a key in both catalogs:\n${problems.join('\n')}`)
  process.exit(1)
}
console.log('no raw text in templates')
