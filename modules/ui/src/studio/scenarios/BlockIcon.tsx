import { CircleHelp, CircleStop, ListChecks, MessageSquarePlus } from 'lucide-react'
import { Icon } from '../Icon'
import type { Step } from './workflow'
import css from './Graph.module.css'

// The picker, diagram, search and inspector share one vocabulary.
const symbols = {
  start: ['play', '#168567', '#e1f5eb'],
  scenario: ['workflow', '#168567', '#e1f5eb'],
  command: ['hist', '#637180', '#edf0f3'],
  end: [CircleStop, '#626b76', '#edf0f3'],
  newMessage: [MessageSquarePlus, '#3673b6', '#eaf2fe'],
  message: ['chat', '#3673b6', '#eaf2fe'],
  question: [CircleHelp, '#256cb7', '#e6f1ff'],
  choice: [ListChecks, '#99661a', '#fff1d8'],
  condition: ['fork', '#a16a16', '#fff2d9'],
  data: ['edit', '#795eb0', '#f1edfa'],
  wait: ['hist', '#637180', '#edf0f3'],
  payment: ['card', '#10815c', '#e3f5ed'],
  request: ['code', '#805ab6', '#f1eafa'],
  support: ['users', '#7051ad', '#f1ecfc'],
  component: ['workflow', '#7051ad', '#f1ecfc'],
} as const
export type SymbolKind = keyof typeof symbols
export function BlockIcon({ kind, size = 28 }: { kind: SymbolKind | Step; size?: number }) {
  const [Glyph, color, background] =
    symbols[typeof kind === 'string' ? kind : (kind.badge ?? kind.kind)]
  const glyph = Math.round(size * 0.61)
  return (
    <span aria-hidden className={css.kind} style={{ color, background, width: size, height: size }}>
      {typeof Glyph === 'string' ? (
        <Icon name={Glyph} size={glyph} />
      ) : (
        <Glyph size={glyph} strokeWidth={1.8} />
      )}
    </span>
  )
}
