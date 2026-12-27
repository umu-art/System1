import {
  canonical,
  inRange,
  object,
  optional,
  readJSON,
  string,
  type Fields,
  type Translate,
} from './shared.ts'

export const methods = ['GET', 'HEAD', 'POST', 'PUT', 'PATCH', 'DELETE', 'OPTIONS'] as const
export const fileKinds = ['document', 'photo', 'video', 'audio'] as const
export type FileKind = (typeof fileKinds)[number]
type Method = (typeof methods)[number]
export const unsafeRetry = (method: Method) => method === 'POST' || method === 'PATCH'

export type Parameter = {
  group: 'path_params' | 'query' | 'headers' | 'body'
  name: string
  mode: 'text' | 'cel' | 'secret' | 'json'
  value: string
  prefix: string
}
export type FileRule = {
  source: string
  kind?: FileKind
  name: string
  encoding?: 'url' | 'base64'
  mimeType: string
}
export type Request = {
  method: Method
  url: string
  timeout: string
  response: 'json' | 'text' | 'file'
  kind?: FileKind
  name: string
  files: FileRule[]
  params: Parameter[]
  body: 'none' | 'json' | 'form' | 'raw'
  raw: string
}
export type WebDraft = {
  kind: 'web'
  id: string
  request: Request
  retry: { attempts: string; delay: string; allow: boolean }
  poll: {
    id: string
    enabled: boolean
    request: Request
    interval: string
    deadline: string
    successWhen: string
    failureWhen: string
    error: string
    timeout: string
  }
  success: string
  error: string
  timeout: string
}

function emptyRequest(): Request {
  return {
    method: 'GET',
    url: '',
    timeout: '',
    response: 'json',
    name: '',
    files: [],
    params: [],
    body: 'none',
    raw: '',
  }
}

export function emptyWeb(id: string, next: string): WebDraft {
  return {
    kind: 'web',
    id,
    request: emptyRequest(),
    retry: { attempts: '1', delay: '', allow: false },
    poll: {
      id: id + '__poll',
      enabled: false,
      request: emptyRequest(),
      interval: '',
      deadline: '',
      successWhen: '',
      failureWhen: '',
      error: '',
      timeout: '',
    },
    success: next,
    error: '',
    timeout: '',
  }
}

function encodeParameter(row: Parameter) {
  switch (row.mode) {
    case 'secret':
      return { $secret: row.value, ...optional('prefix', row.prefix) }
    case 'cel':
      return { $cel: row.value }
    case 'json':
      return readJSON(row.value)
    case 'text':
      return row.value
  }
}

function requestMetadata(r: Request) {
  const pairs = (group: Parameter['group']) =>
    Object.fromEntries(
      r.params.filter((p) => p.group === group).map((p) => [p.name, encodeParameter(p)]),
    )
  const m: Fields = { method: r.method, url: r.url }
  if (r.timeout) m.timeout_ms = Number(r.timeout)
  for (const group of ['path_params', 'query', 'headers'] as const) {
    const rows = pairs(group)
    if (Object.keys(rows).length) m[group] = rows
  }
  if (r.body !== 'none') {
    m.body =
      r.body === 'raw'
        ? { type: 'json', value: readJSON(r.raw) }
        : { type: r.body, value: pairs('body') }
  }
  const response: Fields = { type: r.response }
  if (r.response === 'file') {
    if (r.kind) response.kind = r.kind
    if (r.name) response.name = r.name
  }
  if (r.response === 'json' && r.files.length) {
    response.files = r.files.map((f) => ({
      source: f.source,
      kind: f.kind,
      encoding: f.encoding,
      ...optional('name', f.name),
      ...(f.encoding === 'base64' ? { mimeType: f.mimeType } : {}),
    }))
  }
  return { ...m, response }
}

export function webMetadata(d: WebDraft) {
  const { request, retry, poll } = d
  const http: Fields = requestMetadata(request)
  if (Number(retry.attempts) > 1) {
    http.retry = {
      max_attempts: Number(retry.attempts),
      ...(retry.delay ? { delay_ms: Number(retry.delay) } : {}),
      ...(unsafeRetry(request.method) && retry.allow ? { allow_non_idempotent: true } : {}),
    }
  }
  function exits(success: string, error: string, timeout: string) {
    if (!success && !error && !timeout) return {}
    return {
      on: {
        ...optional('success', success),
        ...optional('error', error),
        ...optional('timeout', timeout),
      },
    }
  }
  return {
    http: { ...http, ...exits(poll.enabled ? poll.id : d.success, d.error, d.timeout) },
    poll: {
      request: requestMetadata(poll.request),
      success_when: poll.successWhen,
      ...optional('failure_when', poll.failureWhen),
      ...(poll.interval ? { interval_ms: Number(poll.interval) } : {}),
      ...(poll.deadline ? { deadline_ms: Number(poll.deadline) } : {}),
      ...exits(d.success, poll.error, poll.timeout),
    },
  }
}

function parameter(group: Parameter['group'], name: string, value: unknown): Parameter {
  const obj = object(value)
  const base = { group, name, prefix: '' }
  if (typeof value === 'string') return { ...base, mode: 'text', value }
  if (typeof obj.$cel === 'string') return { ...base, mode: 'cel', value: obj.$cel }
  if (typeof obj.$secret === 'string')
    return { ...base, mode: 'secret', value: obj.$secret, prefix: string(obj.prefix) }
  return { ...base, mode: 'json', value: JSON.stringify(value) }
}

// Return null when the target representation cannot express the input.
// An array or a single binding must never silently become an empty object.
export function switchBody(r: Request, body: Request['body']): Request | null {
  if (r.body === body) return r
  const other = r.params.filter((p) => p.group !== 'body')
  const fields = r.params.filter((p) => p.group === 'body')
  const updated = { ...r, body }
  if (r.body === 'none') return updated
  const present = r.body === 'raw' ? r.raw.trim().length > 0 : fields.length > 0
  if (body === 'none') return present ? null : { ...updated, params: other, raw: '' }
  if (!present) return { ...updated, params: other, raw: '' }
  if (body === 'raw') {
    if (
      new Set(fields.map((p) => p.name)).size !== fields.length ||
      fields.some((p) => !p.name || encodeParameter(p) === undefined)
    )
      return null
    const raw = JSON.stringify(
      Object.fromEntries(fields.map((p) => [p.name, encodeParameter(p)])),
      null,
      2,
    )
    return { ...updated, params: other, raw }
  }
  if (r.body !== 'raw') return updated
  const decoded = readJSON(r.raw)
  const obj = object(decoded)
  if (decoded !== obj || '$cel' in obj || '$secret' in obj) return null
  const rows = Object.entries(obj).map(([name, v]) => parameter('body', name, v))
  if (rows.some((p) => canonical(obj[p.name]) !== canonical(encodeParameter(p)))) return null
  return { ...updated, raw: '', params: [...other, ...rows] }
}

const num = (x: unknown) => (typeof x === 'number' ? String(x) : '')
function decodeRequest(m: Fields): Request {
  const r = emptyRequest()
  r.method = m.method as Method
  r.url = string(m.url)
  r.timeout = num(m.timeout_ms)
  for (const group of ['path_params', 'query', 'headers'] as const) {
    for (const [name, value] of Object.entries(object(m[group])))
      r.params.push(parameter(group, name, value))
  }
  const body = object(m.body)
  if (body.type === 'json' || body.type === 'form') {
    const obj = object(body.value)
    if (obj === body.value && !('$cel' in obj || '$secret' in obj)) {
      r.body = body.type
      for (const [name, value] of Object.entries(obj)) r.params.push(parameter('body', name, value))
    } else {
      r.body = 'raw'
      r.raw = JSON.stringify(body.value)
    }
  }
  const response = object(m.response)
  r.response = response.type as Request['response']
  r.kind = response.kind as FileKind | undefined
  r.name = string(response.name)
  if (Array.isArray(response.files)) {
    r.files = response.files.map((item) => {
      const f = object(item)
      return {
        source: string(f.source),
        kind: f.kind as FileRule['kind'],
        name: string(f.name),
        encoding: f.encoding as FileRule['encoding'],
        mimeType: string(f.mimeType),
      }
    })
  }
  return r
}

export function decodeWeb(id: string, m: Fields, poll?: Fields): WebDraft {
  const routes = object(m.on)
  const d = emptyWeb(id, string(routes.success))
  d.request = decodeRequest(m)
  d.error = string(routes.error)
  d.timeout = string(routes.timeout)
  const retry = object(m.retry)
  d.retry = {
    attempts: num(retry.max_attempts) || '1',
    delay: num(retry.delay_ms),
    allow: retry.allow_non_idempotent === true,
  }
  if (poll) {
    d.poll = {
      id: d.success,
      enabled: true,
      request: decodeRequest(object(poll.request)),
      interval: num(poll.interval_ms),
      deadline: num(poll.deadline_ms),
      successWhen: string(poll.success_when),
      failureWhen: string(poll.failure_when),
      error: string(object(poll.on).error),
      timeout: string(object(poll.on).timeout),
    }
    d.success = string(object(poll.on).success)
  }
  return d
}

const reservedHeaders =
  /^(host|content-length|transfer-encoding|connection|upgrade|trailer|proxy-authorization|x-s1-external-fetch)$/i
const sensitive =
  /(^|[-_.])(authorization|cookie|password|token|secret|api[-_]?key|access[-_]?key|signature)($|[-_.])/i

function validBinding(v: unknown): boolean {
  if (typeof v === 'string') return !v.includes('\0')
  if (Array.isArray(v)) return v.every(validBinding)
  const obj = object(v)
  if ('$cel' in obj) return Object.keys(obj).length === 1 && !!string(obj.$cel).trim()
  if ('$secret' in obj)
    return (
      /^[a-z][a-z0-9_-]{0,63}$/.test(string(obj.$secret)) &&
      Object.keys(obj).every((k) => k === '$secret' || k === 'prefix') &&
      (obj.prefix === undefined ||
        (typeof obj.prefix === 'string' && /^[ -~]{0,64}$/.test(obj.prefix)))
    )
  return Object.entries(obj).every(
    ([name, value]) =>
      !name.includes('\0') &&
      validBinding(value) &&
      (!sensitive.test(name) || '$secret' in object(value) || '$cel' in object(value)),
  )
}

export function pathKeys(url: string): string[] {
  return [
    ...new Set(
      Array.from(
        url.matchAll(/\/(?:\{|%7B)([A-Za-z][A-Za-z0-9_]*)(?:\}|%7D)(?=\/|\?|$)/g),
        (m) => m[1],
      ),
    ),
  ]
}

export function requestOrigin(raw: string): string {
  try {
    const url = new URL(raw)
    if (
      !/^https:\/\/[^/?#]+/.test(raw) ||
      !url.hostname ||
      raw.length > 8192 ||
      url.username ||
      url.password ||
      /[\s#\\]|%(?![0-9a-fA-F]{2})/.test(raw) ||
      url.search.includes(';') ||
      [...url.searchParams.keys()].some((name) => sensitive.test(name)) ||
      /[{}]/.test(raw.replace(/\/\{[A-Za-z][A-Za-z0-9_]*\}(?=\/|\?|$)/g, ''))
    )
      return ''
    return url.origin
  } catch {
    return ''
  }
}

function requestError(r: Request, poll: boolean, t: Translate): string {
  const timeout = poll ? 10000 : 120000
  if (!methods.includes(r.method) || (poll && r.method !== 'GET'))
    return t('Проверьте метод запроса', 'Check the request method')
  if (!requestOrigin(r.url)) {
    return t(
      'Укажите HTTPS-адрес без пароля, ключей и фрагмента #',
      'Enter an HTTPS URL without credentials, API keys or a # fragment',
    )
  }
  if (r.timeout && !inRange(r.timeout, 1, timeout))
    return t('Тайм-аут, мс', 'Timeout, ms') + ' · 1–' + timeout
  if (!['text', 'json', 'file'].includes(r.response) || (poll && r.response === 'file'))
    return t('Проверьте формат ответа', 'Check the response format')
  if (
    r.response === 'file' &&
    ((r.kind && !fileKinds.includes(r.kind)) || [...r.name].length > 255)
  )
    return t('Проверьте имя и тип файла', 'Check the file name and type')
  if (
    r.response === 'json' &&
    (r.files.length > 10 ||
      r.files.some((f) => {
        const mime = /^[a-zA-Z0-9!#$&^_.+-]+\/[a-zA-Z0-9!#$&^_.+-]+$/
        return (
          !f.source.trim() ||
          [...f.name].length > 255 ||
          (f.kind && !fileKinds.includes(f.kind)) ||
          (f.encoding && f.encoding !== 'url' && f.encoding !== 'base64') ||
          (f.encoding === 'base64' && (f.mimeType.length > 255 || !mime.test(f.mimeType)))
        )
      }))
  )
    return t('Проверьте правила извлечения файлов', 'Check the file extraction rules')

  const paths = new Set(pathKeys(r.url))
  const keys = new Set<string>()
  const count = { path_params: 0, headers: 0, query: 0, body: 0 }
  for (const row of r.params) {
    const { group, name, mode, value } = row
    if (group === 'body' && (r.body === 'none' || r.body === 'raw')) continue
    count[group]++
    const key = group + '/' + (group === 'headers' ? name.toLowerCase() : name)
    if (keys.has(key) || !name.trim())
      return t(
        'У параметров должны быть разные непустые имена',
        'Give each parameter a distinct name',
      )
    keys.add(key)
    if (
      group === 'path_params' &&
      (!paths.delete(name) ||
        !['cel', 'text'].includes(mode) ||
        !value.trim() ||
        ['.', '..'].includes(value))
    )
      return t('Проверьте подстановки в пути URL', 'Check the URL path parameters')
    if (
      group === 'headers' &&
      (reservedHeaders.test(name) ||
        !/^[!#$%&'*+.^_`|~0-9A-Za-z-]+$/.test(name) ||
        mode === 'json' ||
        (name.toLowerCase() === 'content-type' && r.body === 'form') ||
        (mode === 'text' && /[\r\n]/.test(value)))
    )
      return t('Недопустимый заголовок', 'Invalid header') + ' · ' + name
    if (group === 'body' && r.body === 'form' && !/^[A-Za-z0-9_.\[\]-]{1,128}$/.test(name))
      return t('Проверьте имя поля формы', 'Check the form field name')
    if ((name === '$cel' || name === '$secret') && group !== 'path_params')
      return t(
        'Это имя зарезервировано для подстановок',
        'This parameter name is reserved for bindings',
      )
    if (group !== 'path_params' && sensitive.test(name) && mode !== 'secret' && mode !== 'cel')
      return t('Укажите ссылку на секрет сервиса', 'Use a service secret reference') + ' · ' + name
    const parsed = encodeParameter(row)
    if (
      parsed === undefined ||
      !validBinding(parsed) ||
      (mode === 'json' &&
        !(group === 'body' && r.body === 'json') &&
        !['number', 'boolean'].includes(typeof parsed))
    )
      return t('Проверьте значение параметра', 'Check the parameter value') + ' · ' + name
  }
  if (paths.size)
    return t('Задайте значения для', 'Provide values for') + ' ' + [...paths].join(', ')
  if (
    count.path_params > 32 ||
    count.headers > 64 ||
    count.query > 64 ||
    (r.body === 'form' && (count.body === 0 || count.body > 64))
  )
    return t(
      'До 32 подстановок, 64 заголовков, 64 параметров URL и 1–64 полей формы',
      'Use up to 32 path fields, 64 headers, 64 query parameters and 1–64 form fields',
    )
  if (r.body === 'raw' && (readJSON(r.raw) === undefined || !validBinding(readJSON(r.raw))))
    return t(
      'Проверьте JSON, ссылки на секреты и выражения',
      'Check the JSON, secret references and expressions',
    )
  if (
    (r.body === 'json' || r.body === 'raw') &&
    new TextEncoder().encode(JSON.stringify(object((requestMetadata(r) as Fields).body).value))
      .length > 1048576
  )
    return t('Тело запроса больше 1 МиБ', 'The request body exceeds 1 MiB')
  return ''
}

export function webError(d: WebDraft, t: Translate): string {
  const error = requestError(d.request, false, t)
  if (error) return error
  const { retry, poll } = d
  if (
    !inRange(retry.attempts, 1, 5) ||
    (Number(retry.attempts) > 1 && retry.delay && !inRange(retry.delay, 0, 5000))
  )
    return t(
      'От 1 до 5 попыток с задержкой 0–5000 мс',
      'Use 1–5 attempts with a delay of 0–5000 ms',
    )
  if (Number(retry.attempts) > 1 && !retry.allow && unsafeRetry(d.request.method))
    return t(
      'Для повторов подтвердите риск дублирования операции',
      'Acknowledge the risk of performing this action more than once',
    )
  if (poll.enabled) {
    const issue = requestError(poll.request, true, t)
    if (issue) return t('Проверка готовности', 'Status request') + ' · ' + issue
    if (!poll.successWhen.trim() || (poll.failureWhen && !poll.failureWhen.trim()))
      return t('Проверьте условия готовности и ошибки', 'Check the success and failure conditions')
    if (poll.interval && !inRange(poll.interval, 250, 60000))
      return t('Интервал, мс', 'Interval, ms') + ' · 250–60000'
    if (poll.deadline && !inRange(poll.deadline, 1000, 3600000))
      return t('Срок ожидания, мс', 'Deadline, ms') + ' · 1000–3600000'
  }
  return ''
}
