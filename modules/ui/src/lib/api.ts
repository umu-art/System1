import {
  AuthApi,
  BlockApi,
  ChannelApi,
  ClientApi,
  Configuration,
  ContextApi,
  DialogApi,
  MessageApi,
  OwnerApi,
  ServiceApi,
  SalesApi,
  ScenarioBuilderApi,
  WorkflowApi,
  WorkflowRunDtoFromJSON,
  type WorkflowRunDto,
} from 's1-ui-api'
import { toast } from 'sonner'
import { pushApiLog, setDebugDrawerOpen } from '@/lib/debug-log'
import { reportUnauthorized } from '@/lib/session'

function parseJsonSafe(raw: string): unknown {
  if (!raw) return undefined
  try {
    return JSON.parse(raw)
  } catch {
    return raw.slice(0, 500)
  }
}

function shortPath(input: RequestInfo | URL): string {
  const raw = typeof input === 'string' ? input : input instanceof URL ? input.toString() : input.url
  try {
    const u = new URL(raw, window.location.origin)
    return `${u.pathname}${u.search}`
  } catch {
    return raw
  }
}

interface LoggedFetchOptions {
  silentStatuses?: number[]
  silent?: boolean
  omitRequestBody?: boolean
  omitResponseBody?: boolean
  ignoreUnauthorized?: boolean
}

async function loggedFetch(
  input: RequestInfo | URL,
  init?: RequestInit,
  opts?: LoggedFetchOptions,
): Promise<Response> {
  const method = (init?.method || (input instanceof Request ? input.method : 'GET')).toUpperCase()
  const path = shortPath(input)
  const id = `${Date.now()}-${Math.random().toString(36).slice(2, 7)}`
  const started = performance.now()

  let requestBody: unknown
  if (!opts?.omitRequestBody && typeof init?.body === 'string') {
    requestBody = parseJsonSafe(init.body)
  }

  try {
    const res = await window.fetch(input, init)
    if (res.status === 401 && !opts?.ignoreUnauthorized) reportUnauthorized()
    const latencyMs = Math.round(performance.now() - started)

    let responseBody: unknown
    let errorMessage: string | undefined
    try {
      if (!opts?.omitResponseBody) {
        responseBody = parseJsonSafe(await res.clone().text())
      }
      if (!res.ok) {
        if (responseBody && typeof responseBody === 'object' && 'message' in responseBody) {
          errorMessage = String((responseBody as { message: unknown }).message)
        } else if (typeof responseBody === 'string' && responseBody.trim()) {
          errorMessage = responseBody.slice(0, 120)
        } else {
          errorMessage = res.statusText || `HTTP ${res.status}`
        }
      }
    } catch {
      // ignore body read errors
    }

    pushApiLog({
      id,
      timestamp: new Date(),
      method,
      path,
      status: res.status,
      ok: res.ok,
      latencyMs,
      requestBody,
      responseBody,
      errorMessage,
    })

    if (!res.ok && !opts?.silent && !opts?.silentStatuses?.includes(res.status)) {
      const title = `${res.status} · ${method} ${path.split('?')[0]}`
      const opts = {
        description: errorMessage || `Запрос завершился с кодом ${res.status} (${latencyMs} ms)`,
        action: {
          label: 'Лог',
          onClick: () => setDebugDrawerOpen(true, id),
        },
      }
      if (res.status >= 500) {
        toast.error(title, opts)
      } else {
        toast.warning(title, opts)
      }
    }

    return res
  } catch (err) {
    const latencyMs = Math.round(performance.now() - started)
    const errorMessage = err instanceof Error ? err.message : 'Сетевая ошибка'

    pushApiLog({
      id,
      timestamp: new Date(),
      method,
      path,
      status: 0,
      ok: false,
      latencyMs,
      requestBody,
      errorMessage,
    })

    if (!opts?.silent) {
      toast.error(`NET · ${method} ${path.split('?')[0]}`, {
        description: errorMessage,
        action: {
          label: 'Лог',
          onClick: () => setDebugDrawerOpen(true, id),
        },
      })
    }

    throw err
  }
}

const config = new Configuration({
  basePath: '',
  fetchApi: loggedFetch,
})

// Ошибки входа страница показывает сама, а код из письма не попадает в лог запросов.
const authConfig = new Configuration({
  basePath: '',
  fetchApi: (input, init) =>
    loggedFetch(input, init, {
      silent: true,
      omitRequestBody: true,
      ignoreUnauthorized: true,
    }),
})

export const salesApi = new SalesApi(new Configuration({
  basePath: '',
  fetchApi: (input, init) => loggedFetch(input, init, {
    silentStatuses: [404],
    omitRequestBody: true,
    omitResponseBody: true,
  }),
}))

export const authApi = new AuthApi(authConfig)
export const contextApi = new ContextApi(config)
export const ownersApi = new OwnerApi(config)
export const servicesApi = new ServiceApi(config)
export const channelsApi = new ChannelApi(config)
export const clientsApi = new ClientApi(config)
export const dialogsApi = new DialogApi(config)
export const messagesApi = new MessageApi(config)
export const workflowsApi = new WorkflowApi(config)
export const copilotHistoryApi = new ScenarioBuilderApi(new Configuration({
  basePath: '',
  fetchApi: (input, init) => loggedFetch(input, init, { silent: true, omitResponseBody: true }),
}))
export const workflowBlocksApi = new BlockApi(config)
export const workflowRunsApi = workflowsApi

export async function getMessageRunSilent(
  messageId: string,
  userId?: string,
): Promise<WorkflowRunDto | null> {
  const qs = userId ? `?userId=${encodeURIComponent(userId)}` : ''
  const res = await loggedFetch(
    `/api/workflow-engine/run/by-message/${encodeURIComponent(messageId)}${qs}`,
    { headers: { Accept: 'application/json' } },
    { silentStatuses: [404] },
  )
  if (res.status === 404) return null
  if (!res.ok) throw new Error(`HTTP ${res.status}`)
  const json = await res.json()
  return WorkflowRunDtoFromJSON(json)
}

export interface CopilotMessage {
  role: 'user' | 'assistant'
  content: string
  error_code?: string
}

export interface CopilotTraceEvent {
  turn: number
  tool: string
  arguments: unknown
  result: unknown
}

export const usesLocalCopilotProxy = import.meta.env.DEV && Boolean(import.meta.env.VITE_LOCAL_COPILOT)

export interface CopilotBlock {
  id: string
  type: string
  metadata: Record<string, unknown>
}

export interface CopilotBuild {
  status: 'ready' | 'draft' | 'blocked'
  block_count: number
  needs_rebuild?: boolean
  rebuild_issues?: string[]
  expression_check_pending?: boolean
  block_issues: string[]
  workflow_issues: { requirement_id: string; block_ids: string[]; message: string }[] | null
  findings: { kind: string; requirement_id: string; message: string }[]
  configuration_pending: number
}

export interface CopilotConfiguration {
  id: string
  blocks: {
    block_id: string
    block_type: string
    fields: { name: string; secret: boolean; editable: boolean; confirmed: boolean; value: string | null; origin?: string }[]
  }[]
}

export interface CopilotServiceContext {
  serviceId: string
  userId: string
}

export interface CopilotPublicationResult {
  workflowId: string
  title: string
  status: 'published' | 'skipped' | 'failed'
  message?: string
}

export interface CopilotSessionSnapshot {
  id: string
  context?: CopilotServiceContext | null
  dialog: CopilotMessage[]
  specification: unknown
  revision: number
  validation: Record<string, unknown> | null
  trace: CopilotTraceEvent[]
  workflow_blocks?: (CopilotBlock[] | null)[]
  workflow_builds?: (CopilotBuild | null)[]
  workflow_configuration?: (CopilotConfiguration | null)[]
  service_settings?: string[]
}

async function copilotResponse<T>(response: Response): Promise<T> {
  const data = await response.json().catch(() => null)
  if (response.ok && data) return data as T
  const detail = data?.detail
  if (typeof detail === 'string') throw new Error(detail)
  if (detail?.fields) throw new Error(Object.values(detail.fields).join(' '))
  throw new Error(detail?.message ?? 'HTTP ' + response.status)
}

const copilotSessions = '/api/scenario-builder/sessions'

export const copilotApi = {
  async transcribe(sessionId: string, audio: Blob): Promise<{ text: string }> {
    const response = await loggedFetch(`${copilotSessions}/${encodeURIComponent(sessionId)}/voice`, {
      method: 'POST',
      body: audio,
    })
    return copilotResponse(response)
  },

  async saveConfiguration(
    sessionId: string, workflowIndex: number, buildId: string, blockId: string, values: Record<string, string>,
  ): Promise<CopilotSessionSnapshot> {
    const response = await loggedFetch(
      `${copilotSessions}/${encodeURIComponent(sessionId)}/workflows/${workflowIndex}/configuration`,
      {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ build_id: buildId, block_id: blockId, values }),
      },
      { omitRequestBody: true, omitResponseBody: true },
    )
    return copilotResponse(response)
  },

  async createSession(context?: CopilotServiceContext): Promise<CopilotSessionSnapshot> {
    const response = await loggedFetch(copilotSessions, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
      body: JSON.stringify(context ?? null),
    })
    return copilotResponse(response)
  },

  async publishWorkflows(sessionId: string, revision: number): Promise<{ results: CopilotPublicationResult[] }> {
    const response = await loggedFetch(`${copilotSessions}/${encodeURIComponent(sessionId)}/publish`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ revision }),
    })
    return copilotResponse(response)
  },

  async getSession(
    sessionId: string,
    opts?: { silentNotFound?: boolean; signal?: AbortSignal },
  ): Promise<CopilotSessionSnapshot | null> {
    const res = await loggedFetch(
      `${copilotSessions}/${encodeURIComponent(sessionId)}`,
      { headers: { Accept: 'application/json' }, signal: opts?.signal },
      opts?.silentNotFound ? { silentStatuses: [404], silent: Boolean(opts.signal) } : undefined,
    )
    if (res.status === 404 && opts?.silentNotFound) return null
    if (!res.ok) throw new Error(`HTTP ${res.status}`)
    return (await res.json()) as CopilotSessionSnapshot
  },

  async sendMessage(sessionId: string, text: string): Promise<CopilotSessionSnapshot> {
    const res = await loggedFetch(`${copilotSessions}/${encodeURIComponent(sessionId)}/messages`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
      body: JSON.stringify({ text }),
    })
    if (!res.ok) throw new Error(`HTTP ${res.status}`)
    return (await res.json()) as CopilotSessionSnapshot
  },
}

export async function extractApiError(err: unknown): Promise<string> {
  if (err && typeof err === 'object' && 'response' in err) {
    const response = (err as { response?: Response }).response
    if (response) {
      try {
        const text = await response.clone().text()
        const parsed = parseJsonSafe(text)
        if (parsed && typeof parsed === 'object' && 'message' in parsed) {
          return `${response.status}: ${String((parsed as { message: unknown }).message)}`
        }
        if (typeof parsed === 'string' && parsed.trim()) {
          return `${response.status}: ${parsed.slice(0, 120)}`
        }
      } catch {
        return `HTTP ${response.status}`
      }
      return `HTTP ${response.status}`
    }
  }
  return err instanceof Error ? err.message : 'Ошибка запроса'
}

export async function extractValidationError(
  err: unknown,
): Promise<{ message: string; details?: unknown }> {
  if (err && typeof err === 'object' && 'response' in err) {
    const response = (err as { response?: Response }).response
    if (response) {
      try {
        const text = await response.clone().text()
        const parsed = parseJsonSafe(text)
        if (parsed && typeof parsed === 'object') {
          const obj = parsed as { message?: unknown; metadata?: unknown; error?: unknown }
          const message = obj.message
            ? String(obj.message)
            : obj.error
              ? String(obj.error)
              : `HTTP ${response.status}`
          let details: unknown
          if (typeof obj.metadata === 'string' && obj.metadata.trim()) {
            const metaParsed = parseJsonSafe(obj.metadata)
            if (
              metaParsed &&
              typeof metaParsed === 'object' &&
              Object.keys(metaParsed as Record<string, unknown>).length > 0
            ) {
              details = metaParsed
            }
          } else if (obj.metadata && typeof obj.metadata === 'object') {
            details = obj.metadata
          }
          return { message, details }
        }
        if (typeof parsed === 'string' && parsed.trim()) {
          return { message: parsed.slice(0, 200) }
        }
      } catch {
        return { message: `HTTP ${response.status}` }
      }
      return { message: `HTTP ${response.status}` }
    }
  }
  return { message: err instanceof Error ? err.message : 'Ошибка запроса' }
}
