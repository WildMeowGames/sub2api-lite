import { pinyin } from 'pinyin-pro'

const aliases = new Map<string, string[]>()

function nameForms(value: string) {
  const name = value.normalize('NFKC').toLowerCase()
  if (!/\p{Script=Han}/u.test(name)) return [name]
  const cached = aliases.get(name)
  if (cached) return cached
  const syllables = pinyin(name, { toneType: 'none', type: 'array', nonZh: 'consecutive', v: true })
  const full = syllables.join('').replace(/\s/g, '')
  const initials = pinyin(name, { pattern: 'first', toneType: 'none', nonZh: 'consecutive', separator: '' }).replace(/\s/g, '')
  const forms = [name, full, initials]
  if (aliases.size >= 2000) aliases.clear()
  aliases.set(name, forms)
  return forms
}

// Match all words, in any order, across just the supplied display names.
export function nameMatcher(query: string) {
  const words = query.normalize('NFKC').trim().toLowerCase().split(/\s+/).filter(Boolean)
  return (...names: string[]) => {
    if (!words.length) return true
    const forms = names.flatMap(nameForms)
    return words.every(word => forms.some(form => form.includes(word)))
  }
}
