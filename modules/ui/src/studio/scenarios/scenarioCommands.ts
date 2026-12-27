import type { Locale } from '../locale'
import { commandPattern, metadata, type GraphData } from './lifecycle.ts'
import { readGraph, type Step } from './workflow.ts'

export type ScenarioCommand = {
  command: string
  name: string
  workflowId: string
}

export function scenarioName(entries: readonly Pick<Step, 'entry'>[]) {
  return entries.map((step) => step.entry).join(' · ')
}

// A button stores just a command. An active `run` wait has priority over an
// `entry` with the same command, so that name can't reliably start a workflow.
export function publishedCommands(live: ReadonlyMap<string, GraphData>, locale: Locale) {
  const byCommand = new Map<string, ScenarioCommand | null>()
  for (const [workflowId, blocks] of live) {
    const steps = readGraph(blocks, locale)
    if (!steps) continue
    const name = scenarioName([...steps.values()].filter((step) => step.entry))
    for (const block of blocks) {
      if (block.type !== 'command') continue
      const { command, scope, next } = metadata(block)
      if (typeof command !== 'string' || !commandPattern.test(command)) continue
      if (scope !== 'entry' || byCommand.has(command) || !next || steps.get(block.id)?.invalid)
        byCommand.set(command, null)
      else byCommand.set(command, { command, name, workflowId })
    }
  }
  return [...byCommand.values()].filter((item) => item !== null)
}

export function commandsForScenario(
  catalog: readonly ScenarioCommand[],
  workflowId: string,
  blocks: GraphData,
) {
  const local = new Set(blocks.filter((b) => b.type === 'command').map((b) => metadata(b).command))
  return catalog.filter((entry) => entry.workflowId !== workflowId && !local.has(entry.command))
}
