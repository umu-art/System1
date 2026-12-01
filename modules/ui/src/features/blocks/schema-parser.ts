export type JsonObject = Record<string, unknown>

export interface TransitionPortInfo {
  port: string
  required: boolean
  description?: string
  isArrayBranch?: boolean
}

export interface ParsedSchemaField {
  name: string
  required: boolean
  types: string[]
  typeSignature: string
  acceptsRef: boolean
  writeOnly: boolean
  hasDefault: boolean
  defaultValue?: unknown
  enumValues?: unknown[]
  constValue?: unknown
  pattern?: string
  format?: string
  minLength?: number
  maxLength?: number
  minimum?: number
  minItems?: number
  minProperties?: number
  maxProperties?: number
  uniqueItems?: boolean
  description?: string
  isTransitionPort: boolean
  transitionPortName?: string
  children?: ParsedSchemaField[]
  childrenKind?: 'object' | 'array-items'
}

export interface ParsedBlockSchema {
  raw: JsonObject | null
  parseError?: string
  fields: ParsedSchemaField[]
  requiredFields: string[]
  transitionPorts: TransitionPortInfo[]
  searchableFieldNames: string[]
  supportsEntryScope: boolean
  conditionalHint?: string
}

const TRANSITION_PORT_NAMES = new Set([
  'next',
  'onError',
  'default',
  'onSucceeded',
  'onCanceled',
])

function isJsonObject(value: unknown): value is JsonObject {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}

function resolveRefNode(
  node: JsonObject,
  defs: JsonObject,
  visited = new Set<string>(),
): JsonObject {
  const ref = typeof node.$ref === 'string' ? node.$ref : undefined
  if (!ref || !ref.startsWith('#/$defs/') || visited.has(ref)) {
    return node
  }

  const defName = ref.slice('#/$defs/'.length)
  const target = defs[defName]
  if (!isJsonObject(target)) {
    return node
  }

  const nextVisited = new Set(visited)
  nextVisited.add(ref)
  const resolvedTarget = resolveRefNode(target, defs, nextVisited)

  const merged: JsonObject = { ...resolvedTarget, ...node }
  delete merged.$ref
  if (resolvedTarget.description && !node.description) {
    merged.description = resolvedTarget.description
  }
  return merged
}

function normalizeTypes(typeValue: unknown): string[] {
  if (typeof typeValue === 'string') return [typeValue]
  if (Array.isArray(typeValue)) {
    return typeValue.filter((t): t is string => typeof t === 'string')
  }
  return []
}

function hasRefObjectShape(node: JsonObject, defs: JsonObject): boolean {
  if (!isJsonObject(node.properties)) return false
  const refProp = node.properties.ref
  if (!isJsonObject(refProp)) return false
  const resolvedRef = resolveRefNode(refProp, defs)
  return resolvedRef.type === 'string' || typeof resolvedRef.pattern === 'string'
}

function buildTypeSignature(
  node: JsonObject,
  types: string[],
  acceptsRef: boolean,
  defs: JsonObject,
): string {
  if (node.const !== undefined) {
    return `const(${JSON.stringify(node.const)})`
  }

  if (Array.isArray(node.enum) && node.enum.length > 0 && types.length <= 1) {
    const base = types[0] ?? 'enum'
    if (node.enum.length <= 4) {
      return node.enum.map((v) => JSON.stringify(v)).join(' | ')
    }
    return `${base} (enum)`
  }

  if (types.includes('array')) {
    const items = isJsonObject(node.items) ? resolveRefNode(node.items, defs) : undefined
    const itemType = items
      ? normalizeTypes(items.type)[0] ?? 'any'
      : 'any'
    return `array<${itemType}>`
  }

  if (acceptsRef) {
    const scalarTypes = types.filter((t) => t !== 'object')
    if (scalarTypes.length === 0) return '{ ref }'
    return `${scalarTypes.join(' | ')} | { ref }`
  }

  if (types.length > 0) {
    return types.join(' | ')
  }

  return 'any'
}

function parseFieldNode(
  name: string,
  rawNode: JsonObject,
  required: boolean,
  defs: JsonObject,
  depth: number,
  parentPath: string,
): ParsedSchemaField {
  const node = resolveRefNode(rawNode, defs)
  const types = normalizeTypes(node.type)
  const acceptsRef = hasRefObjectShape(node, defs)
  const typeSignature = buildTypeSignature(node, types, acceptsRef, defs)

  let children: ParsedSchemaField[] | undefined
  let childrenKind: ParsedSchemaField['childrenKind']

  if (depth < 2) {
    if (types.includes('array') && isJsonObject(node.items)) {
      const resolvedItem = resolveRefNode(node.items, defs)
      if (isJsonObject(resolvedItem.properties)) {
        const itemRequired = new Set(
          Array.isArray(resolvedItem.required)
            ? resolvedItem.required.filter((r): r is string => typeof r === 'string')
            : [],
        )
        children = Object.entries(resolvedItem.properties)
          .filter((entry): entry is [string, JsonObject] => isJsonObject(entry[1]))
          .map(([childName, childSchema]) =>
            parseFieldNode(
              childName,
              childSchema,
              itemRequired.has(childName),
              defs,
              depth + 1,
              `${name}[]`,
            ),
          )
        childrenKind = 'array-items'
      }
    } else if (
      types.includes('object') &&
      !acceptsRef &&
      isJsonObject(node.properties)
    ) {
      const objRequired = new Set(
        Array.isArray(node.required)
          ? node.required.filter((r): r is string => typeof r === 'string')
          : [],
      )
      children = Object.entries(node.properties)
        .filter((entry): entry is [string, JsonObject] => isJsonObject(entry[1]))
        .map(([childName, childSchema]) =>
          parseFieldNode(
            childName,
            childSchema,
            objRequired.has(childName),
            defs,
            depth + 1,
            name,
          ),
        )
      childrenKind = 'object'
    }
  }

  const isDirectPort = depth === 0 && TRANSITION_PORT_NAMES.has(name)
  const isNestedCasePort = parentPath === 'cases[]' && name === 'next'
  const isTransitionPort = isDirectPort || isNestedCasePort
  const transitionPortName = isNestedCasePort ? 'cases[].next' : isDirectPort ? name : undefined

  return {
    name,
    required,
    types,
    typeSignature,
    acceptsRef,
    writeOnly: node.writeOnly === true,
    hasDefault: 'default' in node,
    defaultValue: node.default,
    enumValues: Array.isArray(node.enum) ? node.enum : undefined,
    constValue: node.const,
    pattern: typeof node.pattern === 'string' ? node.pattern : undefined,
    format: typeof node.format === 'string' ? node.format : undefined,
    minLength: typeof node.minLength === 'number' ? node.minLength : undefined,
    maxLength: typeof node.maxLength === 'number' ? node.maxLength : undefined,
    minimum: typeof node.minimum === 'number' ? node.minimum : undefined,
    minItems: typeof node.minItems === 'number' ? node.minItems : undefined,
    minProperties: typeof node.minProperties === 'number' ? node.minProperties : undefined,
    maxProperties: typeof node.maxProperties === 'number' ? node.maxProperties : undefined,
    uniqueItems: node.uniqueItems === true ? true : undefined,
    description: typeof node.description === 'string' ? node.description : undefined,
    isTransitionPort,
    transitionPortName,
    children,
    childrenKind,
  }
}

function collectSearchableNames(fields: ParsedSchemaField[], prefix = ''): string[] {
  const names: string[] = []
  for (const field of fields) {
    const fullName = prefix ? `${prefix}.${field.name}` : field.name
    names.push(field.name, fullName)
    if (field.children) {
      const childPrefix = field.childrenKind === 'array-items' ? `${fullName}[]` : fullName
      names.push(...collectSearchableNames(field.children, childPrefix))
    }
  }
  return names
}

function extractTransitionPorts(fields: ParsedSchemaField[]): TransitionPortInfo[] {
  const ports: TransitionPortInfo[] = []
  for (const field of fields) {
    if (field.isTransitionPort && field.transitionPortName) {
      ports.push({
        port: field.transitionPortName,
        required: field.required,
        description: field.description,
      })
    }
    if (field.children) {
      for (const child of field.children) {
        if (child.isTransitionPort && child.transitionPortName) {
          ports.push({
            port: child.transitionPortName,
            required: field.required && child.required,
            description: child.description ?? field.description,
            isArrayBranch: field.childrenKind === 'array-items',
          })
        }
      }
    }
  }
  return ports
}

function extractConditionalHint(raw: JsonObject): string | undefined {
  if (!isJsonObject(raw.if) || !isJsonObject(raw.then) || !isJsonObject(raw.else)) {
    return undefined
  }
  const ifReq = Array.isArray(raw.if.required) ? raw.if.required.join(', ') : ''
  const elseReq = Array.isArray(raw.else.required) ? raw.else.required.join(', ') : ''
  const thenNotReq =
    isJsonObject(raw.then.not) && Array.isArray(raw.then.not.required)
      ? raw.then.not.required.join(', ')
      : ''

  if (ifReq && elseReq && thenNotReq) {
    return `Условие схемы: необходимо передать либо ${ifReq}, либо ${elseReq} (взаимоисключающие поля).`
  }
  return undefined
}

export function parseBlockSchema(schemaJson: string): ParsedBlockSchema {
  let parsed: unknown
  try {
    parsed = JSON.parse(schemaJson)
  } catch (err) {
    return {
      raw: null,
      parseError: err instanceof Error ? err.message : 'Некорректный JSON схемы',
      fields: [],
      requiredFields: [],
      transitionPorts: [],
      searchableFieldNames: [],
      supportsEntryScope: false,
    }
  }

  if (!isJsonObject(parsed)) {
    return {
      raw: null,
      parseError: 'Схема не является JSON-объектом',
      fields: [],
      requiredFields: [],
      transitionPorts: [],
      searchableFieldNames: [],
      supportsEntryScope: false,
    }
  }

  const defs = isJsonObject(parsed.$defs) ? parsed.$defs : {}
  const properties = isJsonObject(parsed.properties) ? parsed.properties : {}
  const requiredFields = Array.isArray(parsed.required)
    ? parsed.required.filter((r): r is string => typeof r === 'string')
    : []
  const requiredSet = new Set(requiredFields)

  const fields = Object.entries(properties)
    .filter((entry): entry is [string, JsonObject] => isJsonObject(entry[1]))
    .map(([name, propSchema]) =>
      parseFieldNode(name, propSchema, requiredSet.has(name), defs, 0, ''),
    )

  const scopeField = fields.find((f) => f.name === 'scope')
  const supportsEntryScope = Boolean(
    scopeField?.enumValues?.includes('entry'),
  )

  return {
    raw: parsed,
    fields,
    requiredFields,
    transitionPorts: extractTransitionPorts(fields),
    searchableFieldNames: Array.from(new Set(collectSearchableNames(fields))),
    supportsEntryScope,
    conditionalHint: extractConditionalHint(parsed),
  }
}
