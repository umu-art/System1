import { useSyncExternalStore } from 'react'
import { copilotApi, type CopilotSessionSnapshot } from '@/lib/api'

const COPILOT_SESSION_KEY = 's1-ui-copilot-session'

type Listener = () => void

let currentSession: CopilotSessionSnapshot | null = null
let restoreStarted = false
const listeners = new Set<Listener>()

function emit() {
  listeners.forEach((l) => l())
}

function subscribe(listener: Listener) {
  listeners.add(listener)
  return () => listeners.delete(listener)
}

export function setCopilotSession(snap: CopilotSessionSnapshot | null) {
  currentSession = snap
  if (typeof window !== 'undefined') {
    if (snap?.id) {
      window.sessionStorage.setItem(COPILOT_SESSION_KEY, snap.id)
    } else {
      window.sessionStorage.removeItem(COPILOT_SESSION_KEY)
    }
  }
  emit()
}

export function restoreCopilotSessionOnce() {
  if (restoreStarted || currentSession || typeof window === 'undefined') return
  restoreStarted = true

  const savedId = window.sessionStorage.getItem(COPILOT_SESSION_KEY)
  if (!savedId) return

  void copilotApi
    .getSession(savedId, { silentNotFound: true })
    .then((snap) => {
      if (snap) {
        currentSession = snap
        emit()
      } else {
        window.sessionStorage.removeItem(COPILOT_SESSION_KEY)
      }
    })
    .catch(() => {
      // Оставляем возможность создать новую сессию вручную
    })
}

export function useCopilotSession() {
  const session = useSyncExternalStore(subscribe, () => currentSession)
  return { session, setSession: setCopilotSession }
}
