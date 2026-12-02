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

export function escapeMermaidLabel(text: string): string {
  return text
    .replace(/"/g, "'")
    .replace(/</g, '‹')
    .replace(/>/g, '›')
    .replace(/\r?\n/g, ' ')
    .trim()
}

function hasAnyAcceptsRef(fields: ParsedSchemaField[]): boolean {
  for (const field of fields) {
    if (field.acceptsRef) return true
    if (field.children && hasAnyAcceptsRef(field.children)) return true
  }
  return false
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
