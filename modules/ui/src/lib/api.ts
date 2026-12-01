import {
  ChannelApi,
  ClientApi,
  Configuration,
  DialogApi,
  MessageApi,
  OwnerApi,
  ServiceApi,
} from 's1-ui-api'
import { toast } from 'sonner'
import { pushApiLog, setDebugDrawerOpen } from '@/lib/debug-log'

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
  if (typeof init?.body === 'string') {
    requestBody = parseJsonSafe(init.body)
  }

  try {
    const res = await window.fetch(input, init)
    const latencyMs = Math.round(performance.now() - started)

    let responseBody: unknown
    let errorMessage: string | undefined
    try {
      const text = await res.clone().text()
      responseBody = parseJsonSafe(text)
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

    if (!res.ok && !opts?.silentStatuses?.includes(res.status)) {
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

    toast.error(`NET · ${method} ${path.split('?')[0]}`, {
      description: errorMessage,
      action: {
        label: 'Лог',
        onClick: () => setDebugDrawerOpen(true, id),
      },
    })

    throw err
  }
}

const config = new Configuration({
  basePath: '',
  fetchApi: loggedFetch,
})

export const ownersApi = new OwnerApi(config)
export const servicesApi = new ServiceApi(config)
export const channelsApi = new ChannelApi(config)
export const clientsApi = new ClientApi(config)
export const dialogsApi = new DialogApi(config)
export const messagesApi = new MessageApi(config)

export interface CopilotMessage {
  role: 'user' | 'assistant'
  content: string
}

export interface CopilotTraceEvent {
  turn: number
  tool: string
  arguments: unknown
  result: unknown
}

export interface CopilotSessionSnapshot {
  id: string
  dialog: CopilotMessage[]
  specification: unknown
  revision: number
  validation: Record<string, unknown> | null
  trace: CopilotTraceEvent[]
}

export const copilotApi = {
  async createSession(): Promise<CopilotSessionSnapshot> {
    const res = await loggedFetch('/api/scenario-builder/beta/sessions', {
      method: 'POST',
      headers: { Accept: 'application/json' },
    })
    if (!res.ok) throw new Error(`HTTP ${res.status}`)
    return (await res.json()) as CopilotSessionSnapshot
  },

  async getSession(
    sessionId: string,
    opts?: { silentNotFound?: boolean },
  ): Promise<CopilotSessionSnapshot | null> {
    const res = await loggedFetch(
      `/api/scenario-builder/beta/sessions/${sessionId}`,
      { headers: { Accept: 'application/json' } },
      opts?.silentNotFound ? { silentStatuses: [404] } : undefined,
    )
    if (res.status === 404 && opts?.silentNotFound) return null
    if (!res.ok) throw new Error(`HTTP ${res.status}`)
    return (await res.json()) as CopilotSessionSnapshot
  },

  async sendMessage(sessionId: string, text: string): Promise<CopilotSessionSnapshot> {
    const res = await loggedFetch(`/api/scenario-builder/beta/sessions/${sessionId}/messages`, {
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
