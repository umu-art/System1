import { createContext, useContext, useMemo, type ReactNode } from 'react'
import { commandsForScenario, type ScenarioCommand } from './scenarioCommands'
import type { GraphData } from './lifecycle'

const Commands = createContext<readonly ScenarioCommand[]>([])

export function ScenarioCommands({
  catalog,
  workflowId,
  blocks,
  children,
}: {
  catalog: readonly ScenarioCommand[]
  workflowId: string
  blocks: GraphData
  children: ReactNode
}) {
  const available = useMemo(
    () => commandsForScenario(catalog, workflowId, blocks),
    [catalog, workflowId, blocks],
  )
  return <Commands.Provider value={available}>{children}</Commands.Provider>
}

export function useScenarioCommands() {
  return useContext(Commands)
}
