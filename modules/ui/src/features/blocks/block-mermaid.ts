import type { WorkflowManifestTypeDto } from 's1-ui-api'
import type { MermaidDirection } from '@/components/ui'
import type { ParsedBlockSchema, ParsedSchemaField } from './schema-parser'

export interface PortDiagramOutputField {
  name?: string
  path?: string
  type?: string
  description: string
}

export interface PortDiagramOutputDoc {
  summary?: string
  fields: PortDiagramOutputField[]
}

interface SubgraphGroup {
  id: string
  label: string
  types: string[]
}

const PIPELINE_GROUPS: SubgraphGroup[] = [
  {
    id: 'SG_triggers',
    label: 'Триггеры и ожидания',
    types: ['command', 'wait_message', 'wait_payment'],
  },
  {
    id: 'SG_logic',
    label: 'Логика и память',
    types: ['condition', 'set_value', 'add_value'],
  },
  {
    id: 'SG_integrations',
    label: 'Интеграции и генерация',
    types: ['create_invoice', 'generate_audio', 'generate_video'],
  },
  {
    id: 'SG_communication',
    label: 'Коммуникация',
    types: ['send_message'],
  },
]

const NODE_SUBTITLE_HINTS: Record<string, string> = {
  command: 'entry · next',
  wait_message: 'saveAs · result.text',
  wait_payment: 'onSucceeded / onCanceled',
  condition: 'cases[].next · default',
  set_value: 'input / state · next',
  add_value: '+number · next',
  create_invoice: 'result.paymentId / Url',
  generate_audio: 'result.assetId (audio)',
  generate_video: 'result.assetId (video)',
  send_message: 'text · buttons · media',
}

interface PipelineEdge {
  from: string
  to: string
  label?: string
  dotted?: boolean
}

const PIPELINE_EDGES: PipelineEdge[] = [
  { from: 'command', to: 'wait_message', label: 'next' },
  { from: 'wait_message', to: 'condition', label: 'next' },
  { from: 'condition', to: 'set_value', label: 'case' },
  { from: 'condition', to: 'add_value', label: 'case' },
  { from: 'add_value', to: 'condition', label: 'next' },
  { from: 'condition', to: 'create_invoice', label: 'default' },
  { from: 'condition', to: 'generate_audio', label: 'default' },
  { from: 'condition', to: 'generate_video', label: 'default' },
  { from: 'create_invoice', to: 'wait_payment', label: 'next' },
  { from: 'set_value', to: 'send_message', label: 'next' },
  { from: 'wait_payment', to: 'send_message', label: 'onSucceeded' },
  { from: 'generate_audio', to: 'send_message', label: 'next' },
  { from: 'generate_video', to: 'send_message', label: 'next' },
  { from: 'wait_message', to: 'generate_audio', label: 'result', dotted: true },
  { from: 'wait_message', to: 'generate_video', label: 'result', dotted: true },
  { from: 'create_invoice', to: 'wait_payment', label: 'result', dotted: true },
  { from: 'create_invoice', to: 'send_message', label: 'result', dotted: true },
  { from: 'generate_audio', to: 'send_message', label: 'result', dotted: true },
  { from: 'generate_video', to: 'send_message', label: 'result', dotted: true },
]

export function escapeMermaidLabel(text: string): string {
  return text
    .replace(/"/g, "'")
    .replace(/</g, '‹')
    .replace(/>/g, '›')
    .replace(/\r?\n/g, ' ')
    .trim()
}

function toBlockNodeId(type: string): string {
  return `T_${type.replace(/[^a-zA-Z0-9_]/g, '_')}`
}

function hasAnyAcceptsRef(fields: ParsedSchemaField[]): boolean {
  for (const field of fields) {
    if (field.acceptsRef) return true
    if (field.children && hasAnyAcceptsRef(field.children)) return true
  }
  return false
}

export function buildCatalogPipelineMermaid(
  blockTypes: WorkflowManifestTypeDto[],
  selectedType: string,
  direction: MermaidDirection,
): { code: string; nodeTypeMap: Map<string, string> } {
  const nodeTypeMap = new Map<string, string>()

  if (blockTypes.length === 0) {
    return {
      code: `graph ${direction}\n  EMPTY["Нет блоков в манифесте"]`,
      nodeTypeMap,
    }
  }

  const presentTypes = new Set(blockTypes.map((b) => b.type))
  const groupedSet = new Set(PIPELINE_GROUPS.flatMap((g) => g.types))
  const ungroupedTypes = blockTypes
    .map((b) => b.type)
    .filter((t) => !groupedSet.has(t))

  const lines: string[] = [
    `graph ${direction}`,
    '  classDef selected fill:var(--bg-elevated),stroke:var(--domain-scenario),stroke-width:2.5px',
  ]

  const groupsToRender: SubgraphGroup[] =
    ungroupedTypes.length > 0
      ? [...PIPELINE_GROUPS, { id: 'SG_other', label: 'Прочие блоки', types: ungroupedTypes }]
      : PIPELINE_GROUPS

  for (const group of groupsToRender) {
    const matchingTypes = group.types.filter((t) => presentTypes.has(t))
    if (matchingTypes.length === 0) continue

    lines.push(`  subgraph ${group.id}["${escapeMermaidLabel(group.label)}"]`)
    for (const type of matchingTypes) {
      const nodeId = toBlockNodeId(type)
      nodeTypeMap.set(nodeId, type)
      const hint = NODE_SUBTITLE_HINTS[type]
      const label = hint
        ? `${escapeMermaidLabel(type)}<br/>${escapeMermaidLabel(hint)}`
        : escapeMermaidLabel(type)
      lines.push(`    ${nodeId}["${label}"]`)
    }
    lines.push('  end')
  }

  for (const edge of PIPELINE_EDGES) {
    if (!presentTypes.has(edge.from) || !presentTypes.has(edge.to)) continue
    const fromId = toBlockNodeId(edge.from)
    const toId = toBlockNodeId(edge.to)
    const arrow = edge.dotted ? '-.->' : '-->'
    if (edge.label) {
      lines.push(`  ${fromId} ${arrow}|${escapeMermaidLabel(edge.label)}| ${toId}`)
    } else {
      lines.push(`  ${fromId} ${arrow} ${toId}`)
    }
  }

  if (selectedType && presentTypes.has(selectedType)) {
    lines.push(`  class ${toBlockNodeId(selectedType)} selected`)
  }

  return {
    code: lines.join('\n'),
    nodeTypeMap,
  }
}

export function buildBlockPortMermaid(
  type: string,
  parsed: ParsedBlockSchema,
  outputDoc: PortDiagramOutputDoc | undefined,
  direction: MermaidDirection,
): string {
  const lines: string[] = [
    `graph ${direction}`,
    '  classDef coreNode fill:var(--bg-elevated),stroke:var(--domain-scenario),stroke-width:2.5px',
    '  classDef refNode fill:var(--bg-surface),stroke:var(--domain-copilot),stroke-width:1.5px',
    '  classDef resultNode fill:var(--bg-surface),stroke:var(--domain-analytics),stroke-width:1.5px',
    '  classDef reqPort fill:var(--bg-surface),stroke:var(--domain-scenario),stroke-width:1.5px',
    '  classDef optPort fill:var(--bg-surface),stroke:var(--border-strong),stroke-width:1px',
  ]

  const inputLabel = parsed.supportsEntryScope
    ? 'Старт сценария<br/>scope: entry'
    : 'Входящий переход<br/>предыдущий блок'
  lines.push(`  B_in["${inputLabel}"]`)

  const requiredSummary =
    parsed.requiredFields.length > 0
      ? `required: ${parsed.requiredFields.join(', ')}`
      : 'без обязательных полей'
  const truncatedRequired =
    requiredSummary.length > 48 ? `${requiredSummary.slice(0, 45)}...` : requiredSummary
  lines.push(
    `  B_core["${escapeMermaidLabel(type)}<br/>${escapeMermaidLabel(truncatedRequired)}"]`,
  )
  lines.push('  B_in --> B_core')

  if (hasAnyAcceptsRef(parsed.fields)) {
    lines.push(
      '  B_refs["Источники ref<br/>event.text / input.* / state.* / *.result"]',
    )
    lines.push('  B_refs -.->|ref| B_core')
    lines.push('  class B_refs refNode')
  }

  if (parsed.transitionPorts.length > 0) {
    parsed.transitionPorts.forEach((port, idx) => {
      const portId = `P_${idx}`
      const flags = [
        port.required ? 'required' : 'optional',
        port.isArrayBranch ? 'branch[]' : null,
      ]
        .filter(Boolean)
        .join(' · ')
      const portLabel = `${escapeMermaidLabel(port.port)}<br/>${escapeMermaidLabel(flags)}`
      lines.push(`  ${portId}["${portLabel}"]`)
      lines.push(`  B_core -->|${escapeMermaidLabel(port.port)}| ${portId}`)
      lines.push(`  class ${portId} ${port.required ? 'reqPort' : 'optPort'}`)
    })
  } else {
    lines.push('  P_end["Конец ветки<br/>без портов перехода"]')
    lines.push('  B_core --> P_end')
    lines.push('  class P_end optPort')
  }

  if (outputDoc && outputDoc.fields.length > 0) {
    const fieldLines = outputDoc.fields
      .slice(0, 6)
      .map((field) => escapeMermaidLabel(field.path ?? field.name ?? 'field'))
    lines.push(`  B_result["‹id›.result<br/>${fieldLines.join('<br/>')}"]`)
    lines.push('  B_core -.->|result| B_result')
    lines.push('  class B_result resultNode')
  }

  lines.push('  class B_core coreNode')

  return lines.join('\n')
}
