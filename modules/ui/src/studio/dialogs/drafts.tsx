import { createContext, useContext, useEffect, useState, type ReactNode } from 'react'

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
  confirmLeave: (text: string) => boolean
  allowUnload: () => void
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
  const [drafts, setDrafts] = useState<Drafts>({})
  const dirty = Object.keys(drafts).length > 0
  useEffect(() => {
    if (!dirty) return
    window.addEventListener('beforeunload', warn)
    return allowUnload
  }, [dirty])
  function update(key: string, draft: Draft) {
    setDrafts((previous) => {
      const next = { ...previous }
      if (draft.text || draft.attachments?.length || draft.sending) next[key] = draft
      else delete next[key]
      return next
    })
  }
  return (
    <Context.Provider
      value={{
        drafts,
        update,
        allowUnload,
        confirmLeave: (text) => !dirty || window.confirm(text),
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
