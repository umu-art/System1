import type { WorkflowBlockDto as Block } from 's1-ui-api'
import { object, readJSON } from './shared.ts'
import type { QuestionDraft } from './model.ts'

export type Mention = {
  id: string
  start: number
  from: string
  to: string
  before: string
  after: string
}
export function mentions(before: QuestionDraft, after: QuestionDraft, blocks: Block[]) {
  const changes = new Map<string, Set<string>>()
  for (const rule of after.rules) {
    if (!['min', 'max'].includes(rule.type)) continue
    const old = before.rules.find((r) => r.id === rule.id && r.type === rule.type)
    if (
      !old ||
      !/^\d+$/.test(old.argument) ||
      !/^\d+$/.test(rule.argument) ||
      Number(rule.argument) === Number(old.argument) ||
      !Number.isSafeInteger(Number(rule.argument)) ||
      Number(rule.argument) < 1
    )
      continue
    if (!changes.has(old.argument)) changes.set(old.argument, new Set())
    changes.get(old.argument)!.add(String(Number(rule.argument)))
  }
  if (!changes.size) return []
  const result: Mention[] = []
  for (const block of blocks) {
    if (block.type !== 'send_message') continue
    const text = object(readJSON(block.metadata)).text
    if (typeof text !== 'string') continue
    // Offer each occurrence separately. Text and a formula in a retry message
    // may both refer to the same old limit, or only one of them may do so.
    for (const match of text.matchAll(/\d+/g)) {
      const from = match[0],
        start = match.index,
        end = start + from.length
      const targets = changes.get(from)
      if (!targets || targets.size !== 1) continue
      const left = text.slice(0, start),
        right = text.slice(end)
      if (
        /[\p{L}_/%#=]$|\d[.,]$/u.test(left) ||
        /^[\p{L}_/]|^[.,]\d/u.test(right) ||
        /https?:\/\/\S*$/i.test(left)
      )
        continue
      result.push({
        id: block.id,
        start,
        from,
        to: [...targets][0],
        before: (start > 48 ? '…' : '') + left.slice(-48),
        after: right.slice(0, 48) + (right.length > 48 ? '…' : ''),
      })
    }
  }
  return result
}
export function updateMentions(blocks: Block[], approved: Mention[]) {
  return blocks.map((block) => {
    const matches = approved.filter((m) => m.id === block.id).sort((a, b) => b.start - a.start)
    if (!matches.length) return block
    const data = object(readJSON(block.metadata))
    if (typeof data.text !== 'string' || block.type !== 'send_message')
      throw Error('Text is missing')
    let text = data.text
    for (const { start, from, to } of matches) {
      if (text.slice(start, start + from.length) !== from) throw Error('Text changed')
      text = text.slice(0, start) + to + text.slice(start + from.length)
    }
    return { ...block, metadata: JSON.stringify({ ...data, text }) }
  })
}
