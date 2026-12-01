import { useSyncExternalStore } from 'react'
import type { WorkflowRunDto } from 's1-ui-api'

export interface SessionRunEntry {
  run: WorkflowRunDto
  serviceId?: string
  entryBlockId?: string
  dialogId?: string
  clientId?: string
  messageIds?: string[]
  recordedAt: string
}

const STORAGE_KEY = 's1-ui-session-runs'

let entries: SessionRunEntry[] = loadInitial()
const listeners = new Set<() => void>()

function loadInitial(): SessionRunEntry[] {
  if (typeof window === 'undefined') return []
  try {
    const raw = window.sessionStorage.getItem(STORAGE_KEY)
    if (!raw) return []
    const parsed = JSON.parse(raw)
    return Array.isArray(parsed) ? parsed : []
  } catch {
    return []
  }
}

function persist() {
  if (typeof window !== 'undefined') {
    try {
      window.sessionStorage.setItem(STORAGE_KEY, JSON.stringify(entries.slice(0, 100)))
    } catch {
      // ignore storage quota errors
    }
  }
  for (const listener of listeners) {
    listener()
  }
}

export function upsertSessionRun(
  run: WorkflowRunDto,
  meta?: {
    serviceId?: string
    entryBlockId?: string
    dialogId?: string
    clientId?: string
    messageId?: string
  },
) {
  const idx = entries.findIndex((e) => e.run.runId === run.runId)
  const prev = idx >= 0 ? entries[idx] : undefined
  const messageIds = new Set<string>(prev?.messageIds ?? [])
  if (meta?.messageId) {
    messageIds.add(meta.messageId)
  }

  const nextEntry: SessionRunEntry = {
    run,
    serviceId: meta?.serviceId ?? prev?.serviceId,
    entryBlockId: meta?.entryBlockId ?? prev?.entryBlockId,
    dialogId: meta?.dialogId ?? prev?.dialogId,
    clientId: meta?.clientId ?? prev?.clientId,
    messageIds: messageIds.size > 0 ? Array.from(messageIds) : undefined,
    recordedAt: prev?.recordedAt ?? new Date().toISOString(),
  }

  if (idx >= 0) {
    entries = [nextEntry, ...entries.slice(0, idx), ...entries.slice(idx + 1)]
  } else {
    entries = [nextEntry, ...entries].slice(0, 100)
  }
  persist()
}

function subscribe(listener: () => void) {
  listeners.add(listener)
  return () => {
    listeners.delete(listener)
  }
}

function getSnapshot() {
  return entries
}

export function useSessionRuns(): SessionRunEntry[] {
  return useSyncExternalStore(subscribe, getSnapshot, getSnapshot)
}
