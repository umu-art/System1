export type Locale = 'ru' | 'en'
export type Translate = (ru: string, en: string) => string
export const translate =
  (locale: Locale): Translate =>
  (ru, en) =>
    locale === 'ru' ? ru : en

// wait_message.saveAs stores a flat input name. set_value accepts a writable path.
export const saveAsPath = /^input\.[A-Za-z]\w{0,63}$/
export const writePath = /^(input|state|dialog)(?:\.[A-Za-z]\w*)+$/

export type Target = string | { id: string; text: string }
export const targetId = (target: Target) => (typeof target === 'string' ? target : target.id)
export const optional = (key: string, value: string) => (value ? { [key]: value } : {})

export function inRange(value: string, min: number, max: number) {
  return /^\d+$/.test(value) && Number(value) >= min && Number(value) <= max
}

export type Fields = Record<string, unknown>
export function object(value: unknown): Fields {
  return value && typeof value === 'object' && !Array.isArray(value) ? (value as Fields) : {}
}

export function string(value: unknown): string {
  return typeof value === 'string' ? value : ''
}

// JSON.parse drops repeated keys and can round long numbers. Never use its
// result to replace the original if the tokens would change on serialization.
export function readJSON(source: string): unknown {
  try {
    const value = JSON.parse(source)
    const tokens = (s: string) =>
      s.match(/"(?:[^"\\]|\\.)*"|-?\d+(?:\.\d+)?(?:[eE][+-]?\d+)?/g) ?? []
    const before = tokens(source)
    const after = tokens(JSON.stringify(value))
    if (before.length !== after.length) return undefined
    const numbers = (a: string[]) => a.filter((v) => v[0] !== '"').sort()
    const canonical = numbers(after)
    if (numbers(before).some((n, i) => n !== canonical[i])) return undefined
    return value
  } catch {
    return undefined
  }
}

export function canonical(value: unknown) {
  return JSON.stringify(value, (_, v) =>
    v && typeof v === 'object' && !Array.isArray(v)
      ? Object.fromEntries(
          Object.keys(v)
            .sort()
            .map((k) => [k, v[k]]),
        )
      : v,
  )
}
