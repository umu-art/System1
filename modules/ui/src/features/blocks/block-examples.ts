import type { WorkflowBlockDto } from 's1-ui-api'
import type { ParsedBlockSchema, ParsedSchemaField } from './schema-parser'

export interface BlockExampleBundle {
  block: WorkflowBlockDto
  parsedMetadata: Record<string, unknown>
  isFallback: boolean
}

export interface BlockResultField {
  path: string
  type: string
  description: string
}

export interface BlockOutputDoc {
  summary: string
  fields: BlockResultField[]
}

function synthesizeFieldValue(field: ParsedSchemaField): unknown {
  if (field.hasDefault) return field.defaultValue
  if (field.constValue !== undefined) return field.constValue
  if (field.enumValues && field.enumValues.length > 0) return field.enumValues[0]
  if (field.isTransitionPort) return `step.${field.name}_target`
  if (field.writeOnly) return `<${field.name.toUpperCase()}>`

  const primaryType = field.types[0]
  switch (primaryType) {
    case 'boolean':
      return true
    case 'integer':
    case 'number':
      return field.minimum ?? 1
    case 'array':
      return field.children
        ? [
            Object.fromEntries(
              field.children
                .filter((c) => c.required)
                .map((c) => [c.name, synthesizeFieldValue(c)]),
            ),
          ]
        : []
    case 'object':
      return field.children
        ? Object.fromEntries(
            field.children
              .filter((c) => c.required)
              .map((c) => [c.name, synthesizeFieldValue(c)]),
          )
        : field.acceptsRef
          ? { ref: 'input.value' }
          : {}
    default:
      return `<${field.name}>`
  }
}

export function buildBlockExample(
  type: string,
  parsedSchema: ParsedBlockSchema,
): BlockExampleBundle {
  const fallbackMeta: Record<string, unknown> = {}
  for (const field of parsedSchema.fields) {
    if (field.required || field.isTransitionPort) {
      fallbackMeta[field.name] = synthesizeFieldValue(field)
    }
  }

  return {
    block: {
      id: `step.${type}`,
      type,
      metadata: JSON.stringify(fallbackMeta),
    },
    parsedMetadata: fallbackMeta,
    isFallback: true,
  }
}
