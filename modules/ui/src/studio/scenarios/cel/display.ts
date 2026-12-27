import type { Locale } from '@/studio/locale'
import { templateParts } from './syntax.ts'
import type { Variable } from './variables.ts'

// Aliases are a view over the original text. Do not parse user text as an alias:
// literal angle quotes, whitespace and the formula itself must round-trip unchanged.
type Mark = { from: number; to: number; start: number; end: number; label: string }
type TextView = { text: string; marks: Mark[] }

export function messageView(source: string, variables: Variable[], locale: Locale): TextView {
  const names = new Map(variables.map((item) => [item.path, item]))
  const marks: Mark[] = []
  let text = ''
  let offset = 0
  let formulas = 0
  for (const part of templateParts(source)) {
    if (!part.closed) break
    const from = part.start - 2
    const to = part.end + 2
    const formula = source.slice(part.start, part.end).trim()
    const item = names.get(formula)
    let label = item?.label
    // Canvas and review can render without the service-wide list. A dialog path
    // still identifies the variable, though it may be unset for this recipient.
    if (!item && /^dialog\.[A-Za-z]\w*(?:\.(?:[A-Za-z]\w*|\d+))*$/.test(formula)) {
      const name = formula.slice('dialog.'.length)
      label = variables.some((v) => v.label === name)
        ? (locale === 'ru' ? 'Переменные диалога' : 'Dialog variables') + ' · ' + name
        : name
    }
    if (item && variables.some((other) => other !== item && other.label === item.label)) {
      label = item.group + ' · ' + item.label
    }
    if (!label) {
      const size = /^size\((.+)\)(?:\s*([+-])\s*(\d+))?$/.exec(formula)
      const origin = size && names.get(size[1])
      if (size && origin && (origin.kind === 'string' || origin.kind === 'list')) {
        const measure =
          origin.kind === 'list'
            ? locale === 'ru'
              ? 'Элементов в'
              : 'Items in'
            : locale === 'ru'
              ? 'Длина'
              : 'Length of'
        label = measure + ' ' + origin.label + (size[2] ? ' ' + size[2] + ' ' + size[3] : '')
      } else label = (locale === 'ru' ? 'Формула ' : 'Formula ') + ++formulas
    }
    label = '‹' + label.replace(/\s+/g, ' ') + '›'
    text += source.slice(offset, from)
    marks.push({ from, to, label, start: text.length, end: text.length + label.length })
    text += label
    offset = to
  }
  return { text: text + source.slice(offset), marks }
}

function position(view: TextView, index: number, end: boolean) {
  let delta = 0
  for (const mark of view.marks) {
    if (index <= mark.start) break
    if (index < mark.end) return end ? mark.to : mark.from
    delta = mark.to - mark.end
  }
  return index + delta
}

export function sourceRange(view: TextView, start: number, end: number) {
  return { start: position(view, start, false), end: position(view, end, true) }
}

export function visibleCaret(view: TextView, index: number) {
  let delta = 0
  for (const mark of view.marks) {
    if (index <= mark.from) break
    if (index < mark.to) return mark.end
    delta = mark.end - mark.to
  }
  return index + delta
}

// A native textarea handles composition, selection and line breaks. Map the
// changed span back to source using the caret to disambiguate repeated labels.
export function editMessage(
  source: string,
  view: TextView,
  next: string,
  caret: number,
  selection?: { start: number; end: number },
) {
  if (
    selection &&
    selection.start < selection.end &&
    selection.start <= caret &&
    view.text.slice(0, selection.start) === next.slice(0, selection.start) &&
    view.text.slice(selection.end) === next.slice(caret)
  ) {
    const { start, end } = sourceRange(view, selection.start, selection.end)
    const insert = next.slice(selection.start, caret)
    return {
      value: source.slice(0, start) + insert + source.slice(end),
      caret: start + insert.length,
    }
  }
  if (next === view.text) return { value: source, caret: position(view, caret, true) }
  let before = 0
  let after = 0
  while (
    after < next.length - caret &&
    after < view.text.length - before &&
    view.text.at(-after - 1) === next.at(-after - 1)
  )
    after++
  while (before < caret && before < view.text.length - after && view.text[before] === next[before])
    before++
  const { start, end } = sourceRange(view, before, view.text.length - after)
  const insert = next.slice(before, next.length - after)
  return {
    value: source.slice(0, start) + insert + source.slice(end),
    caret: start + insert.length,
  }
}
