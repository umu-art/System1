import type { WorkflowBlockDto as Block } from 's1-ui-api'
import { templateParts, replacePath } from '../cel/syntax.ts'
import { writes, rows } from '../cel/variables.ts'
import { object, readJSON, type Fields } from './shared.ts'

// Only rewrite expressions and references that the executor evaluates.
// A URL, customer message, literal JSON string or secret name is never a reference.
type Destination = string | { waitId: string }

export function retarget(block: Block, from: string, destination: Destination): Block {
  // CEL expressions use steps.<id>.result, whereas a ref starts with the block ID.
  const refPath =
    typeof destination === 'string' ? destination : destination.waitId + '.result.text'
  const to = typeof destination === 'string' ? destination : 'steps.' + refPath
  const m = object(readJSON(block.metadata))
  let changed = false
  function update(
    target: Fields,
    key: string,
    mode: 'template' | 'ref' | 'expression' = 'expression',
  ) {
    const raw = target[key]
    if (typeof raw !== 'string') return
    let result = raw
    if (mode === 'ref') {
      if (raw === from || raw.startsWith(from + '.')) result = refPath + raw.slice(from.length)
    } else if (mode === 'template') {
      for (const part of templateParts(raw).reverse()) {
        if (!part.closed) continue
        result =
          result.slice(0, part.start) +
          replacePath(raw.slice(part.start, part.end), from, to) +
          result.slice(part.end)
      }
    } else result = replacePath(raw, from, to)
    if (raw !== result) {
      target[key] = result
      changed = true
    }
  }
  function ref(data: unknown) {
    update(object(data), 'ref', 'ref')
  }
  switch (block.type) {
    case 'send_message':
      if (m.syntaxVersion !== 1) update(m, 'text', 'template')
      for (const value of [m.text, m.media, m.fileIds, ...rows(m.fileIds)]) ref(value)
      for (const button of rows(m.buttons)) ref(button.url)
      break
    case 'wait_payment':
      ref(m.paymentId)
      break
    case 'set_value':
    case 'add_value':
      ref(m.value)
      break
    case 'condition':
      for (const branch of rows(m.cases)) {
        update(branch, 'ref', 'ref')
        update(branch, 'expr')
      }
      break
    case 'set':
      update(m, 'expect')
      for (const row of rows(m.assign))
        for (const key of ['value', 'min', 'max', 'when', 'match', 'update']) update(row, key)
      break
    case 'poll_http':
    case 'http': {
      const poll = block.type === 'poll_http'
      const request = poll ? object(m.request) : m
      if (poll) {
        update(m, 'success_when')
        update(m, 'failure_when')
      }
      for (const file of rows(object(request.response).files)) update(file, 'source')
      const todo = ['query', 'path_params', 'body', 'headers'].map((k) => request[k])
      while (todo.length) {
        const value = todo.pop()
        if (Array.isArray(value)) {
          for (const item of value) todo.push(item)
        } else if (value && typeof value === 'object') {
          const field = object(value)
          if ('$secret' in field) continue
          if ('$cel' in field) update(field, '$cel')
          else for (const x of Object.values(field)) todo.push(x)
        }
      }
      break
    }
    default:
      for (const key of Object.keys(object(m.args))) update(object(m.args), key)
  }
  return changed ? { ...block, metadata: JSON.stringify(m) } : block
}

export function answerLinks(others: Block[], from: string, to: Destination) {
  if (
    !from ||
    from === to ||
    (typeof to === 'string' && !/^(input|state|dialog)\.[a-zA-Z]\w*(\.[A-Za-z]\w*)*$/.test(to))
  )
    return { shared: false, changes: [] }
  const shared =
    from.startsWith('dialog.') ||
    others.some((b) =>
      writes(b.type, object(readJSON(b.metadata))).some((w) => {
        const path = w.keys.join('.')
        return path === from || path.startsWith(from + '.') || from.startsWith(path + '.')
      }),
    )
  const changes = others.map((b) => retarget(b, from, to)).filter((b, i) => b !== others[i])
  return { shared, changes }
}
