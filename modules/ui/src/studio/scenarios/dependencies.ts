import { fileId, serviceFile } from './attachments/model.ts'
import type { HttpCredentialReference } from 's1-ui-api'
import type { Locale } from '../locale'
import type { GraphData } from './lifecycle'

type Fields = Record<string, unknown>
type Dependencies = {
  files: Map<string, string>
  sales: boolean
  credentials: HttpCredentialReference[]
  missingComponents: string[]
  invalid: boolean
}
export type DependencyInput = {
  userId: string
  serviceId: string
  blocks: GraphData
  locale: Locale
  signal?: AbortSignal
}
export type DependencyIssue = {
  severity: 'error'
  message: string
  blockId?: string
}
function object(value: unknown): value is Fields {
  return value !== null && typeof value === 'object' && !Array.isArray(value)
}

// Component settings replace a field of an inner step before execution.
// Resolve on a copy, including escaped JSON pointer segments and array indices.
function bind(root: unknown, path: unknown, value: unknown) {
  if (typeof path !== 'string' || !path.startsWith('/') || value === undefined) return false
  const parts = path.slice(1).split('/')
  let node = root
  for (const [i, part] of parts.entries()) {
    const key = part.replaceAll('~1', '/').replaceAll('~0', '~')
    const last = i === parts.length - 1
    if (Array.isArray(node)) {
      if (!/^\d+$/.test(key) || Number(key) >= node.length) return false
      if (last) node[Number(key)] = value
      else node = node[Number(key)]
    } else if (object(node)) {
      if (last)
        Object.defineProperty(node, key, {
          value,
          enumerable: true,
          writable: true,
          configurable: true,
        })
      else node = Object.hasOwn(node, key) ? node[key] : undefined
    } else return false
  }
  return true
}

function requestOrigin(url: unknown) {
  if (typeof url !== 'string' || !/^https:\/\/[^/?#]+/i.test(url) || /[\\#]/.test(url)) return
  try {
    const parsed = new URL(url)
    if (!parsed.username && !parsed.password && parsed.hostname) return parsed.origin
  } catch {
    // Never put the request URL in an error.
  }
}

export function listDependencies(blocks: GraphData, components: string[] = []): Dependencies {
  const output: Dependencies = {
    files: new Map(),
    sales: false,
    credentials: [],
    invalid: false,
    missingComponents: [],
  }
  const references = new Map<string, HttpCredentialReference>()
  const missing = new Set<string>()
  const catalog = new Map<string, Fields>()
  let remaining = 10000

  function register(definition: unknown, depth = 0) {
    if (!object(definition) || depth > 16 || !Array.isArray(definition.blocks)) return
    catalog.set(definition.name + '@' + definition.version, definition)
    for (const child of definition.blocks) {
      if (object(child) && object(child.metadata)) register(child.metadata.definition, depth + 1)
    }
  }

  function http(request: Fields) {
    const origin = requestOrigin(request.url)
    function collect(value: unknown) {
      if (Array.isArray(value)) {
        for (const item of value) collect(item)
      } else if (object(value)) {
        if (Object.hasOwn(value, '$secret')) {
          const name = value.$secret
          if (
            !origin ||
            typeof name !== 'string' ||
            !/^[a-z][a-z0-9_-]{0,63}$/.test(name) ||
            Object.keys(value).some((k) => k !== '$secret' && k !== 'prefix') ||
            ('prefix' in value &&
              (typeof value.prefix !== 'string' || !/^[ -~]{0,64}$/.test(value.prefix)))
          ) {
            output.invalid = true
            return
          }
          references.set(origin + '/' + name, { origin, name })
        } else if (!Object.hasOwn(value, '$cel')) {
          for (const item of Object.values(value)) collect(item)
        }
      }
    }
    for (const key of ['headers', 'query']) {
      const params = request[key]
      if (object(params)) for (const value of Object.values(params)) collect(value)
    }
    const body = request.body
    if (!object(body)) return
    if (body.type === 'json' || body.type === 'form') collect(body.value)
    if (body.type === 'multipart' && object(body.value)) collect(body.value.fields)
  }

  function visit(type: unknown, data: unknown, blockId: string, depth = 0) {
    if (!object(data) || typeof type !== 'string' || depth > 16 || --remaining < 0) {
      output.invalid = true
      return
    }
    // Runtime references refer to a future reply or API result. Only literal
    // service files can be checked before the user publishes.
    if (type === 'send_message' && Array.isArray(data.fileIds))
      for (const id of data.fileIds)
        if (fileId(id) && !output.files.has(id)) output.files.set(id, blockId)
    if (type === 'create_invoice') output.sales = true
    if (type === 'http') http(data)
    if (type === 'poll_http' && object(data.request)) http(data.request)
    if (data.definition === undefined && data.version === undefined && type !== 'component') return
    const ref = type + '@' + data.version
    const definition = data.definition ?? catalog.get(ref)
    if (definition === undefined && typeof data.version === 'number') {
      missing.add(ref)
      return
    }
    if (!object(definition) || !Array.isArray(definition.blocks)) {
      output.invalid = true
      return
    }
    const children: unknown[] = structuredClone(definition.blocks)
    const values = object(data.settings) ? data.settings : {}
    if (object(definition.settings)) {
      for (const [name, setting] of Object.entries(definition.settings)) {
        if (!object(setting)) {
          output.invalid = true
          continue
        }
        const target = children.find((child) => object(child) && child.id === setting.block)
        const value = Object.hasOwn(values, name) ? values[name] : setting.default
        if (!object(target) || !bind(target.metadata, setting.field, value)) output.invalid = true
      }
    }
    for (const child of children) {
      if (!object(child)) output.invalid = true
      else visit(child.type, child.metadata, blockId, depth + 1)
    }
  }

  try {
    for (const source of components) register(JSON.parse(source))
    const parsed = blocks.map((block) => ({
      id: block.id,
      type: block.type,
      data: JSON.parse(block.metadata) as unknown,
    }))
    for (const { data } of parsed) if (object(data)) register(data.definition)
    for (const { id, type, data } of parsed) visit(type, data, id)
  } catch {
    output.invalid = true
  }
  return { ...output, credentials: [...references.values()], missingComponents: [...missing] }
}

type Studio = typeof import('../api')
type Reader = {
  filesApi?: Pick<(typeof import('../messages/files'))['filesApi'], 'getFile'>
  salesApi: Pick<Studio['salesApi'], 'getSalesConnection'>
  workflowsApi: Pick<Studio['workflowsApi'], 'listHttpCredentials'>
  workflowBlocksApi: Pick<Studio['workflowBlocksApi'], 'getWorkflowManifest'>
}

export async function verifyDependencies(
  { userId, serviceId, blocks, locale, signal }: DependencyInput,
  reader?: Reader,
): Promise<DependencyIssue[]> {
  const t = (ru: string, en: string) => (locale === 'ru' ? ru : en)
  const error = (message: string): DependencyIssue => ({ severity: 'error', message })
  const cancelled = error(t('Проверка настроек прервана.', 'Settings check interrupted.'))
  if (signal?.aborted) return [cancelled]
  let deps = listDependencies(blocks)
  const invalid = error(
    t(
      'Не удалось разобрать настройки блока или ссылку на ключ API.',
      'Could not read a block setting or API key reference.',
    ),
  )
  if (deps.invalid) return [invalid]
  if (!deps.files.size && !deps.sales && !deps.credentials.length && !deps.missingComponents.length)
    return []
  const { workflowBlocksApi, workflowsApi, salesApi } = reader ?? (await import('../api'))
  const opts: RequestInit = { signal, cache: 'no-store', redirect: 'error' }
  if (deps.missingComponents.length) {
    try {
      const catalog = await workflowBlocksApi.getWorkflowManifest({ userId, serviceId }, opts)
      deps = listDependencies(blocks, catalog.components)
      if (deps.invalid) return [invalid]
      if (deps.missingComponents.length)
        return [
          error(
            t('В сервисе нет версии компонента ', 'Component version missing from the service: ') +
              deps.missingComponents.join(', '),
          ),
        ]
    } catch {
      return [
        error(
          t(
            'Не удалось проверить версии компонентов сервиса.',
            'Could not check service component versions.',
          ),
        ),
      ]
    }
  }
  const issues: DependencyIssue[] = []
  if (signal?.aborted) return [cancelled]
  if (deps.files.size) {
    const filesApi = reader?.filesApi ?? (await import('../messages/files')).filesApi
    const entries = [...deps.files]
    for (let i = 0; i < entries.length; i += 4) {
      if (signal?.aborted) return [cancelled]
      const results = await Promise.all(
        entries.slice(i, i + 4).map(async ([id, blockId]) => {
          try {
            const file = await filesApi.getFile({ id, serviceId }, opts)
            if (file.id === id && serviceFile(file, serviceId)) return
            if (file.id === id && file.serviceId === serviceId && file.dialogId)
              return {
                ...error(
                  t(
                    'Вложение доступно только в одном диалоге. Для всех клиентов выберите файл сервиса.',
                    'This file belongs to one conversation. Choose a service file to use it for every customer.',
                  ),
                ),
                blockId,
              }
          } catch (cause) {
            if (!(object(cause) && object(cause.response) && cause.response.status === 404))
              return {
                ...error(
                  t(
                    'Не удалось проверить вложение сообщения.',
                    'Could not check a message attachment.',
                  ),
                ),
                blockId,
              }
          }
          return {
            ...error(
              t(
                'Файл сообщения недоступен. Замените его или уберите вложение.',
                'A message attachment is unavailable. Replace or remove it.',
              ),
            ),
            blockId,
          }
        }),
      )
      for (const result of results) if (result) issues.push(result)
    }
  }
  if (deps.credentials.length) {
    try {
      const existing = await workflowsApi.listHttpCredentials({ serviceId }, opts)
      if (!Array.isArray(existing)) throw Error()
      for (const key of deps.credentials) {
        if (!existing.some((k) => k.origin === key.origin && k.name === key.name))
          issues.push(
            error(t('Нет ключа API ', 'Missing API key ') + key.name + ' · ' + key.origin),
          )
      }
    } catch {
      issues.push(
        error(
          t('Не удалось проверить ключи API сервиса.', 'Could not check the service’s API keys.'),
        ),
      )
    }
  }
  if (deps.sales && !signal?.aborted) {
    try {
      const connection = await salesApi.getSalesConnection({ serviceId }, opts)
      if (typeof connection?.test !== 'boolean') throw Error()
    } catch (e) {
      const missing = object(e) && object(e.response) && e.response.status === 404
      issues.push(
        error(
          missing
            ? t(
                'Проверьте подключение ЮKassa в настройках оплаты сервиса.',
                'Check the YooKassa connection in the service’s payment settings.',
              )
            : t(
                'Не удалось проверить подключение ЮKassa.',
                'Could not check the YooKassa connection.',
              ),
        ),
      )
    }
  }
  return signal?.aborted ? [cancelled] : issues
}
