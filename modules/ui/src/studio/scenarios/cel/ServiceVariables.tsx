import { createContext, useContext, useMemo, type ReactNode } from 'react'
import type { WorkflowBlockDto } from 's1-ui-api'
import { serviceDialogVariables } from './variables'

const DialogKeys = createContext<ReturnType<typeof serviceDialogVariables>>(new Map())

// The editor only knows graph definitions. Never fetch a real customer's values
// for authoring, and never carry suggestions over to a different service.
export function ServiceVariables({
  blocks,
  children,
}: {
  blocks: readonly (readonly WorkflowBlockDto[])[]
  children: ReactNode
}) {
  const catalog = useMemo(() => serviceDialogVariables(blocks), [blocks])
  return <DialogKeys.Provider value={catalog}>{children}</DialogKeys.Provider>
}

export function useDialogKeys() {
  return useContext(DialogKeys)
}
