import { BlockIcon } from './BlockIcon'
import type { Step } from './workflow'
import css from './DestinationLabel.module.css'

function preview(step: Step) {
  const hint = step.hint.replace(/\s+/g, ' ').trim()
  return step.title + (hint ? ' · ' + (hint.length > 65 ? hint.slice(0, 64) + '…' : hint) : '')
}
export function targetItems(options: Map<string, Step>) {
  const entries = [...options.values()].map((step) => ({ id: step.id, label: preview(step), step }))
  const repeated = entries.filter((item) =>
    entries.some((other) => item !== other && item.label === other.label),
  )
  for (const item of repeated) {
    const to = item.step.routes.map((e) => options.get(e.target)).find(Boolean)
    const from = entries.find((o) => o.step.routes.some((e) => e.target === item.id))
    const context = to ? '→ ' + preview(to) : from ? '← ' + preview(from.step) : ''
    if (context) {
      item.step = { ...item.step, hint: [item.step.hint, context].filter(Boolean).join(' · ') }
      item.label += ' · ' + context
    }
  }
  return entries.map((item) => {
    const matches = repeated.filter((o) => o.label === item.label)
    if (matches.length < 2) return item
    const suffix = ' · ' + (matches.indexOf(item) + 1)
    return {
      ...item,
      label: item.label + suffix,
      step: { ...item.step, title: item.step.title + suffix },
    }
  })
}

export function destinationLabel(
  step: Step | undefined,
  label: string,
  icon?: 'end' | 'newMessage' | 'scenario' | 'command',
  detail?: string,
) {
  const kind = step ?? icon
  if (!kind) return label
  const hint = step?.hint.replace(/\s+/g, ' ').trim() ?? detail

  return (
    <span className={css.option}>
      <BlockIcon kind={kind} size={26} />
      <span className={css.copy}>
        <span>{step?.title ?? label}</span>
        {hint && <span title={hint}>{hint}</span>}
      </span>
    </span>
  )
}
