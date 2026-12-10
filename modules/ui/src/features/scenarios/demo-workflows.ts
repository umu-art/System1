import type { WorkflowBlockDto } from 's1-ui-api'

export interface ParsedBlockMeta {
  command?: string
  scope?: string
  priority?: number
  saveAs?: string
  text?: string
  url?: string
  ref?: string
  value?: unknown
  next?: string
  default?: string
  onSucceeded?: string
  onCanceled?: string
  onError?: string
  on?: Record<string, unknown>
  conflict?: string
  invalid?: string
  cases?: Array<{
    predicate?: string
    expr?: string
    ref?: string
    transform?: string
    value?: unknown
    next?: string
  }>
  buttons?: Array<{
    text?: string
    command?: string
    url?: string | { ref?: string }
  }>
  [key: string]: unknown
}

export interface BlockTransition {
  label: string
  kind: 'next' | 'default' | 'cases' | 'onSucceeded' | 'onCanceled' | 'onError'
  targetId: string
}

export function parseBlockMetadata(raw: string): {
  parsed: ParsedBlockMeta | null
  parseError?: string
} {
  if (!raw.trim()) return { parsed: {} }
  try {
    const val: unknown = JSON.parse(raw)
    if (val && typeof val === 'object' && !Array.isArray(val)) {
      return { parsed: val as ParsedBlockMeta }
    }
    return { parsed: null, parseError: 'metadata должен быть JSON-объектом' }
  } catch (err) {
    return {
      parsed: null,
      parseError: err instanceof Error ? err.message : 'Некорректный JSON',
    }
  }
}

export function isEntryBlock(block: WorkflowBlockDto): boolean {
  const { parsed } = parseBlockMetadata(block.metadata)
  return parsed?.scope === 'entry'
}

export function extractBlockTransitions(meta: ParsedBlockMeta | null): BlockTransition[] {
  if (!meta) return []
  const transitions: BlockTransition[] = []
  for (const [port, target] of Object.entries(meta.on ?? {})) {
    if (typeof target === 'string') transitions.push({ label: port, kind: 'cases', targetId: target })
  }
  for (const port of ['conflict', 'invalid'] as const) {
    if (typeof meta[port] === 'string') transitions.push({ label: port, kind: 'onError', targetId: meta[port] })
  }

  if (typeof meta.next === 'string' && meta.next) {
    transitions.push({ label: 'next', kind: 'next', targetId: meta.next })
  }

  if (Array.isArray(meta.cases)) {
    meta.cases.forEach((c, idx) => {
      if (c && typeof c === 'object' && typeof (c as Record<string, unknown>).next === 'string') {
        const branch = c as Record<string, unknown>
        const targetId = branch.next as string
        const pred = typeof branch.expr === 'string' ? branch.expr : typeof branch.predicate === 'string' ? branch.predicate : `#${idx + 1}`
        const val = branch.value !== undefined ? String(branch.value) : ''
        transitions.push({
          label: `cases[${idx + 1}] ${pred}${val ? ` ${val}` : ''}`,
          kind: 'cases',
          targetId,
        })
      }
    })
  }

  if (typeof meta.default === 'string' && meta.default) {
    transitions.push({ label: 'default', kind: 'default', targetId: meta.default })
  }
  if (typeof meta.onSucceeded === 'string' && meta.onSucceeded) {
    transitions.push({ label: 'onSucceeded', kind: 'onSucceeded', targetId: meta.onSucceeded })
  }
  if (typeof meta.onCanceled === 'string' && meta.onCanceled) {
    transitions.push({ label: 'onCanceled', kind: 'onCanceled', targetId: meta.onCanceled })
  }
  if (typeof meta.onError === 'string' && meta.onError) {
    transitions.push({ label: 'onError', kind: 'onError', targetId: meta.onError })
  }

  return transitions
}

export function orderWorkflowBlocks(blocks: WorkflowBlockDto[]): WorkflowBlockDto[] {
  if (blocks.length <= 1) return blocks

  const byId = new Map<string, WorkflowBlockDto>(blocks.map((b) => [b.id, b]))
  const inDegree = new Map<string, number>(blocks.map((b) => [b.id, 0]))
  const adj = new Map<string, string[]>()

  for (const b of blocks) {
    const { parsed } = parseBlockMetadata(b.metadata)
    const targets = extractBlockTransitions(parsed).map((t) => t.targetId)
    adj.set(b.id, targets)
    for (const target of targets) {
      if (byId.has(target)) {
        inDegree.set(target, (inDegree.get(target) ?? 0) + 1)
      }
    }
  }

  const strictEntries = blocks.filter(isEntryBlock)
  const zeroInDegree = blocks.filter((b) => (inDegree.get(b.id) ?? 0) === 0)

  const seeds: WorkflowBlockDto[] =
    strictEntries.length > 0
      ? strictEntries
      : zeroInDegree.length > 0
        ? zeroInDegree
        : [blocks[0]]

  const visited = new Set<string>()
  const ordered: WorkflowBlockDto[] = []
  const queue: string[] = seeds.map((s) => s.id)

  while (queue.length > 0) {
    const id = queue.shift()!
    if (visited.has(id)) continue
    const block = byId.get(id)
    if (!block) continue
    visited.add(id)
    ordered.push(block)
    for (const nextId of adj.get(id) ?? []) {
      if (!visited.has(nextId) && byId.has(nextId)) {
        queue.push(nextId)
      }
    }
  }

  for (const b of blocks) {
    if (!visited.has(b.id)) {
      ordered.push(b)
    }
  }

  return ordered
}

export function summarizeEntryTriggers(blocks: WorkflowBlockDto[]): string[] {
  const triggers: string[] = []
  for (const b of blocks) {
    const { parsed } = parseBlockMetadata(b.metadata)
    if (!parsed || parsed.scope !== 'entry') continue
    if (typeof parsed.command === 'string' && parsed.command) {
      triggers.push(parsed.command)
    } else {
      triggers.push(`${b.type} (entry)`)
    }
  }
  return triggers
}
