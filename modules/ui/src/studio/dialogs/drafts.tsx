import { createContext, useContext, useEffect, useSyncExternalStore, type ReactNode } from 'react'

import type { Attachment } from './compose'

export interface Draft {
  text: string
  attachments?: Attachment[]
  failed?: string
  sending?: boolean
  error?: 'upload' | 'size' | 'send' | 'unknown'
}
type Drafts = Record<string, Draft>
interface Store {
  drafts: Drafts
  update: (key: string, draft: Draft) => void
  allowUnload: () => void
}
let current: Drafts = {}
const listeners = new Set<() => void>()
function subscribe(onChange: () => void) {
  listeners.add(onChange)
  return () => {
    listeners.delete(onChange)
  }
}
function replaceDrafts(next: Drafts) {
  current = next
  listeners.forEach((listener) => listener())
}
function update(key: string, draft: Draft) {
  const next = { ...current }
  if (draft.text || draft.attachments?.length || draft.sending) next[key] = draft
  else delete next[key]
  replaceDrafts(next)
}
export function discardDrafts() {
  replaceDrafts({})
}
export function hasDrafts() {
  return Object.keys(current).length > 0
}
function warn(event: BeforeUnloadEvent) {
  event.preventDefault()
  event.returnValue = true
}
function allowUnload() {
  window.removeEventListener('beforeunload', warn)
}
const Context = createContext<Store | null>(null)
export function DraftProvider({ children }: { children: ReactNode }) {
  const drafts = useSyncExternalStore(subscribe, () => current)
  const dirty = Object.keys(drafts).length > 0
  useEffect(() => {
    if (!dirty) return
    window.addEventListener('beforeunload', warn)
    return allowUnload
  }, [dirty])
  return (
    <Context.Provider
      value={{
        drafts,
        update,
        allowUnload,
      }}
    >
      {children}
    </Context.Provider>
  )
}

export function useDrafts() {
  const value = useContext(Context)
  if (!value) throw new Error('Missing DraftProvider')
  return value
}
