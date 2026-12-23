import { useEffect, useState } from 'react'
import { copilotApi, copilotHistoryApi, type CopilotSessionSnapshot } from '@/lib/api'

const COPILOT_SESSION_KEY = 's1-ui-copilot-session'
const MAX_REPLY_CHECKS = 100

export async function openCopilotSession(id: string, serviceId?: string, signal?: AbortSignal) {
  const snap = await copilotApi.getSession(id, { silentNotFound: true, signal })
  return snap?.context?.serviceId === serviceId ? snap : null
}

async function restoreSession(key: string, serviceId: string | undefined, signal: AbortSignal) {
  const savedId = sessionStorage.getItem(key)
  if (savedId) {
    const saved = await openCopilotSession(savedId, serviceId, signal)
    if (saved) return saved
    if (!signal.aborted) sessionStorage.removeItem(key)
  }
  if (!serviceId || signal.aborted) return null
  const page = await copilotHistoryApi.listCopilotSessions({ serviceId, page: 0, size: 1 }, { signal })
  const latest = page.items[0]
  return latest ? openCopilotSession(latest.id, serviceId, signal) : null
}

export function useCopilotSession(serviceId?: string) {
  const key = serviceId ? `${COPILOT_SESSION_KEY}:${serviceId}` : COPILOT_SESSION_KEY
  const [session, setCurrent] = useState<CopilotSessionSnapshot | null>(null)
  const [restoring, setRestoring] = useState(true)
  const [restoreFailed, setRestoreFailed] = useState(false)
  const [attempt, setAttempt] = useState(0)
  const pendingId = session?.dialog.at(-1)?.error_code === 'pending' ? session.id : undefined

  function setSession(snap: CopilotSessionSnapshot) {
    setRestoreFailed(false)
    setCurrent(snap)
  }

  useEffect(() => {
    const controller = new AbortController()
    const { signal } = controller
    setRestoring(true)
    setRestoreFailed(false)
    restoreSession(key, serviceId, signal)
      .then((snap) => {
        if (!signal.aborted) setCurrent(snap)
      })
      .catch(() => {
        if (!signal.aborted) setRestoreFailed(true)
      })
      .finally(() => {
        if (!signal.aborted) setRestoring(false)
      })
    return () => controller.abort()
  }, [key, serviceId, attempt])

  useEffect(() => {
    if (session?.id) sessionStorage.setItem(key, session.id)
  }, [key, session?.id])

  useEffect(() => {
    if (!pendingId || restoring || restoreFailed) return
    const controller = new AbortController()
    const { signal } = controller
    let remaining = MAX_REPLY_CHECKS
    let timer = setTimeout(checkReply, 3000)
    async function checkReply() {
      try {
        const next = await openCopilotSession(pendingId!, serviceId, signal)
        if (signal.aborted) return
        if (next?.dialog.at(-1)?.error_code !== 'pending') setCurrent(next)
        else if (--remaining > 0) timer = setTimeout(checkReply, 3000)
        else setRestoreFailed(true)
      } catch {
        if (!signal.aborted) setRestoreFailed(true)
      }
    }
    return () => {
      clearTimeout(timer)
      controller.abort()
    }
  }, [pendingId, serviceId, restoring, restoreFailed])

  return { session, setSession, restoring, pending: Boolean(pendingId), restoreFailed, retryRestore: () => setAttempt((n) => n + 1) }
}
