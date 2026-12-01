import { useSyncExternalStore } from 'react'

export interface ApiLogEntry {
  id: string
  timestamp: Date
  method: string
  path: string
  status: number
  ok: boolean
  latencyMs: number
  requestBody?: unknown
  responseBody?: unknown
  errorMessage?: string
}

type Listener = () => void

let entries: ApiLogEntry[] = []
let drawerOpen = false
let selectedEntryId: string | null = null
const listeners = new Set<Listener>()

function emit() {
  listeners.forEach((l) => l())
}

export function pushApiLog(entry: ApiLogEntry) {
  entries = [entry, ...entries].slice(0, 120)
  emit()
}

export function clearApiLogs() {
  entries = []
  selectedEntryId = null
  emit()
}

export function setDebugDrawerOpen(open: boolean, entryId?: string) {
  drawerOpen = open
  if (entryId) selectedEntryId = entryId
  emit()
}

export function setSelectedLogId(id: string | null) {
  selectedEntryId = id
  emit()
}

function subscribe(listener: Listener) {
  listeners.add(listener)
  return () => listeners.delete(listener)
}

export function useDebugLog() {
  const logs = useSyncExternalStore(subscribe, () => entries)
  const open = useSyncExternalStore(subscribe, () => drawerOpen)
  const selectedId = useSyncExternalStore(subscribe, () => selectedEntryId)

  return {
    logs,
    open,
    selectedId,
    errorCount: logs.filter((l) => !l.ok).length,
    setOpen: setDebugDrawerOpen,
    setSelectedId: setSelectedLogId,
    clear: clearApiLogs,
  }
}
