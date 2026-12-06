import type { WorkflowBlockDto } from 's1-ui-api'
import type { MermaidDirection } from '@/components/ui'
import {
  extractBlockTransitions,
  isEntryBlock,
  orderWorkflowBlocks,
  parseBlockMetadata,
  type ParsedBlockMeta,
} from './demo-workflows'

export interface WorkflowMermaidResult {
  code: string
  nodeMap: Map<string, WorkflowBlockDto>
  dataRefCount: number
}

interface DataRefEdge {
  sourceBlockId: string
  targetBlockId: string
  field: string
}

function truncateText(text: string, maxLen: number): string {
  if (text.length <= maxLen) return text
  return `${text.slice(0, Math.max(1, maxLen - 1)).trimEnd()}…`
}

function sanitizeNodeSegment(raw: string, maxLen = 34): string {
  const cleaned = raw
    .replace(/"/g, "'")
    .replace(/</g, '‹')
    .replace(/>/g, '›')
    .replace(/[\r\n\t]+/g, ' ')
    .replace(/\s{2,}/g, ' ')
    .trim()
  return truncateText(cleaned, maxLen)
}

function sanitizeEdgeLabel(raw: string, maxLen = 28): string {
  const cleaned = raw
    .replace(/"/g, "'")
    .replace(/</g, '‹')
    .replace(/>/g, '›')
    .replace(/\|/g, '/')
    .replace(/[\r\n\t]+/g, ' ')
    .replace(/\s{2,}/g, ' ')
    .trim()
  return truncateText(cleaned, maxLen)
}

function formatBlockHint(block: WorkflowBlockDto, meta: ParsedBlockMeta | null): string {
  if (!meta) return block.type
  if (meta.definition && typeof meta.definition === 'object') {
    const d = meta.definition as Record<string, unknown>
    if (typeof d.name === 'string') return String(d.title || d.name) + ' · v' + String(d.version)
  }

  if (block.type === 'preset') return String(meta.presetType) + ' · v' + String(meta.version)

  switch (block.type) {
    case 'command': {
      if (typeof meta.command === 'string' && meta.command) {
        return meta.scope === 'entry' ? `${meta.command} · entry` : meta.command
      }
      return meta.scope === 'entry' ? 'command · entry' : 'command'
    }
    case 'wait_message': {
      if (typeof meta.saveAs === 'string' && meta.saveAs) {
        return `saveAs: ${meta.saveAs}`
      }
      return meta.scope === 'entry' ? 'wait_message · entry' : 'wait_message'
    }
    case 'wait_payment': {
      if (
        meta.paymentId &&
        typeof meta.paymentId === 'object' &&
        'ref' in meta.paymentId &&
        typeof (meta.paymentId as { ref: unknown }).ref === 'string'
      ) {
        const ref = (meta.paymentId as { ref: string }).ref
        const tail = ref.split('.').slice(-2).join('.')
        return `payment: ${tail}`
      }
      return 'wait_payment'
    }
    case 'condition': {
      const count = Array.isArray(meta.cases) ? meta.cases.length : 0
      return `cases: ${count}`
    }
    case 'send_message': {
      if (typeof meta.text === 'string' && meta.text.trim()) {
        return meta.text.trim()
      }
      if (
        meta.text &&
        typeof meta.text === 'object' &&
        'ref' in meta.text &&
        typeof (meta.text as { ref: unknown }).ref === 'string'
      ) {
        return `ref: ${(meta.text as { ref: string }).ref}`
      }
      if (meta.media !== undefined) {
        return 'send media'
      }
      if (Array.isArray(meta.buttons) && meta.buttons.length > 0) {
        return `buttons: ${meta.buttons.length}`
      }
      return 'send_message'
    }
    case 'create_invoice': {
      if (
        meta.amount &&
        typeof meta.amount === 'object' &&
        'value' in meta.amount &&
        'currency' in meta.amount
      ) {
        const amt = meta.amount as { value: unknown; currency: unknown }
        return `${String(amt.value)} ${String(amt.currency)}`
      }
      if (typeof meta.description === 'string' && meta.description) {
        return meta.description
      }
      return 'create_invoice'
    }
    case 'generate_audio':
    case 'generate_video': {
      if (typeof meta.model === 'string' && meta.model) {
        return `model: ${meta.model}`
      }
      return block.type
    }
    case 'set_value':
    case 'add_value': {
      if (typeof meta.ref === 'string' && meta.ref) {
        const op = block.type === 'add_value' ? '+=' : '='
        const val =
          meta.value !== undefined && typeof meta.value !== 'object' ? String(meta.value) : '...'
        return `${meta.ref} ${op} ${val}`
      }
      return block.type
    }
    default:
      return block.type
  }
}

function wrapNodeShape(mermaidId: string, label: string, block: WorkflowBlockDto): string {
  const entry = isEntryBlock(block)
  if ((block.type === 'command' || block.type === 'wait_message') && entry) {
    return `${mermaidId}(["${label}"])`
  }
  switch (block.type) {
    case 'wait_message':
    case 'wait_payment':
    case 'command':
      return `${mermaidId}{{"${label}"}}`
    case 'condition':
      return `${mermaidId}{"${label}"}`
    case 'send_message':
      return `${mermaidId}("${label}")`
    case 'create_invoice':
    case 'generate_audio':
    case 'generate_video':
      return `${mermaidId}[["${label}"]]`
    case 'set_value':
    case 'add_value':
    default:
      return `${mermaidId}["${label}"]`
  }
}

function extractRefEdgesForBlock(
  targetBlockId: string,
  meta: ParsedBlockMeta | null,
  sortedCandidateIds: string[],
): DataRefEdge[] {
  if (!meta) return []
  const refs: string[] = []

  const walk = (val: unknown) => {
    if (Array.isArray(val)) {
      for (const item of val) walk(item)
      return
    }
    if (val && typeof val === 'object') {
      const obj = val as Record<string, unknown>
      if (typeof obj.ref === 'string') {
        refs.push(obj.ref)
      }
      for (const [key, child] of Object.entries(obj)) {
        if (key === 'definition') continue
        if (child && typeof child === 'object') {
          walk(child)
        }
      }
    }
  }

  walk(meta)

  const edges: DataRefEdge[] = []
  for (const refPath of refs) {
    // Match "<blockId>.result" or "<blockId>.result.<field>" (block IDs may contain dots).
    for (const candidateId of sortedCandidateIds) {
      if (candidateId === targetBlockId) continue
      const prefix = `${candidateId}.result`
      if (refPath === prefix) {
        edges.push({ sourceBlockId: candidateId, targetBlockId, field: 'result' })
        break
      }
      if (refPath.startsWith(`${prefix}.`)) {
        const field = refPath.slice(prefix.length + 1) || 'result'
        edges.push({ sourceBlockId: candidateId, targetBlockId, field })
        break
      }
    }
  }

  return edges
}

export function buildWorkflowMermaid({
  blocks,
  direction,
  showDataRefs = false,
  showButtonTransitions = false,
  selectedBlockId = null,
  activeBlockId = null,
  activeStatus,
}: {
  blocks: WorkflowBlockDto[]
  direction: MermaidDirection
  showDataRefs?: boolean
  showButtonTransitions?: boolean
  selectedBlockId?: string | null
  activeBlockId?: string | null
  activeStatus?: string
}): WorkflowMermaidResult {
  const ordered = orderWorkflowBlocks(blocks)
  const nodeMap = new Map<string, WorkflowBlockDto>()

  if (ordered.length === 0) {
    return {
      code: `graph ${direction}\n  EMPTY["Нет блоков в сценарии"]`,
      nodeMap,
      dataRefCount: 0,
    }
  }

  const idToMermaid = new Map<string, string>()
  const parsedByBlockId = new Map<string, ParsedBlockMeta | null>()

  ordered.forEach((block, index) => {
    const mermaidId = `N${index}`
    nodeMap.set(mermaidId, block)
    idToMermaid.set(block.id, mermaidId)
    parsedByBlockId.set(block.id, parseBlockMetadata(block.metadata).parsed)
  })

  const commandNodes = new Map<string, string>()
  if (showButtonTransitions) {
    for (const block of ordered) {
      const command = parsedByBlockId.get(block.id)?.command
      const nodeId = idToMermaid.get(block.id)
      if (block.type === 'command' && typeof command === 'string' && nodeId) {
        commandNodes.set(command, nodeId)
      }
    }
  }

  const lines: string[] = [`graph ${direction}`]

  for (const block of ordered) {
    const mermaidId = idToMermaid.get(block.id)!
    const meta = parsedByBlockId.get(block.id) ?? null
    const title = sanitizeNodeSegment(block.id, 36)
    const hint = sanitizeNodeSegment(formatBlockHint(block, meta), 30)
    const label = hint && hint !== title ? `${title}\\n${hint}` : title
    lines.push(`  ${wrapNodeShape(mermaidId, label, block)}`)
  }

  for (const block of ordered) {
    const srcId = idToMermaid.get(block.id)!
    const meta = parsedByBlockId.get(block.id) ?? null
    const transitions = extractBlockTransitions(meta)
    for (const tr of transitions) {
      const dstId = idToMermaid.get(tr.targetId)
      if (!dstId) continue
      const isDotted =
        tr.kind === 'default' || tr.kind === 'onCanceled' || tr.kind === 'onError'
      const arrow = isDotted ? '-.->' : '-->'
      lines.push(`  ${srcId} ${arrow}|${sanitizeEdgeLabel(tr.label)}| ${dstId}`)
    }
    if (showButtonTransitions && Array.isArray(meta?.buttons)) {
      for (const button of meta.buttons) {
        if (!button || typeof button.command !== 'string') continue
        const destination = commandNodes.get(button.command)
        if (!destination) continue
        const label = typeof button.text === 'string' ? button.text : button.command
        lines.push(`  ${srcId} -->|${sanitizeEdgeLabel(label)}| ${destination}`)
      }
    }
  }

  const sortedCandidateIds = [...idToMermaid.keys()].sort((a, b) => b.length - a.length)
  const dedupedDataRefs = new Map<string, DataRefEdge>()

  for (const block of ordered) {
    const found = extractRefEdgesForBlock(
      block.id,
      parsedByBlockId.get(block.id) ?? null,
      sortedCandidateIds,
    )
    for (const edge of found) {
      const key = `${edge.sourceBlockId}::${edge.targetBlockId}::${edge.field}`
      if (!dedupedDataRefs.has(key)) {
        dedupedDataRefs.set(key, edge)
      }
    }
  }

  const dataRefCount = dedupedDataRefs.size
  if (showDataRefs && dataRefCount > 0) {
    for (const edge of dedupedDataRefs.values()) {
      const srcId = idToMermaid.get(edge.sourceBlockId)
      const dstId = idToMermaid.get(edge.targetBlockId)
      if (!srcId || !dstId) continue
      lines.push(`  ${srcId} -.->|${sanitizeEdgeLabel(`ref: ${edge.field}`)}| ${dstId}`)
    }
  }

  lines.push('  classDef entry fill:#d977061f,stroke:#d97706,color:var(--text-primary)')
  lines.push('  classDef selected fill:#2563eb24,stroke:#2563eb,color:var(--text-primary)')
  lines.push('  classDef activeWaiting fill:#7c3aed29,stroke:#7c3aed,color:var(--text-primary)')
  lines.push('  classDef activeFailed fill:#dc262626,stroke:#dc2626,color:var(--text-primary)')

  for (const block of ordered) {
    const mermaidId = idToMermaid.get(block.id)!
    if (activeBlockId && block.id === activeBlockId) {
      const cls = activeStatus === 'failed' ? 'activeFailed' : 'activeWaiting'
      lines.push(`  class ${mermaidId} ${cls}`)
    } else if (selectedBlockId && block.id === selectedBlockId) {
      lines.push(`  class ${mermaidId} selected`)
    } else if (isEntryBlock(block)) {
      lines.push(`  class ${mermaidId} entry`)
    }
  }

  return {
    code: lines.join('\n'),
    nodeMap,
    dataRefCount,
  }
}
