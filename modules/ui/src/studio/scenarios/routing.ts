import type { WorkflowBlockDto } from 's1-ui-api'
import { object, string, translate, type Locale } from './blocks/shared.ts'
import type { Issue } from './lifecycle'
import type { Step } from './workflow'

// Work on executor blocks, never the collapsed canvas. A question's prompt
// advances immediately, but its internal wait makes a return to it safe.
function transitions(blocks: WorkflowBlockDto[]) {
  const entries = new Set<string>()
  const immediate = new Map<string, string>()
  const decisions = new Map<string, string[]>()
  const mutating = new Set<string>()
  for (const block of blocks) {
    const { id, type } = block
    let m
    try {
      m = object(JSON.parse(block.metadata))
    } catch {
      continue // inspectPlan handles damaged records and missing destinations.
    }
    if (type === 'command' && m.scope === 'entry') {
      // Re-entering a start command does not wait for it to be typed.
      entries.add(id)
    } else if (type === 'condition') {
      const fallback = string(m.default)
      const cases = Array.isArray(m.cases) ? m.cases.map((c) => string(object(c).next)) : []
      if (fallback && cases.every((v) => v === fallback)) immediate.set(id, fallback)
      decisions.set(id, [...cases, fallback])
      continue
    } else if (type === 'set' || type === 'set_value' || type === 'add_value') {
      if (m.invalid || m.conflict || m.onError) continue
      mutating.add(id)
    } else if (type !== 'send_message') continue
    // Include an unfinished source so that a first connection is checked too.
    immediate.set(id, string(m.next))
  }
  // Reverse edges let us find all automatic paths to a step in one walk.
  const incoming = new Map<string, string[]>()
  for (const [from, to] of immediate) {
    if (!to) continue
    const list = incoming.get(to) ?? []
    list.push(from)
    incoming.set(to, list)
  }
  function reaching(ends: string[], unchanged = false) {
    const seen = new Set(ends)
    for (const id of seen)
      for (const from of incoming.get(id) ?? [])
        if (!unchanged || !mutating.has(from)) seen.add(from)
    return seen
  }
  return { entries, immediate, decisions, mutating, reaching }
}

export function filterTargets(
  blocks: WorkflowBlockDto[],
  sourceId: string,
  options: ReadonlyMap<string, Step>,
  replacedTargets?: ReadonlySet<string>,
) {
  const { entries, immediate, decisions, mutating, reaching } = transitions(blocks)
  const excluded = new Set(entries)
  const branches = decisions.get(sourceId)
  if (immediate.has(sourceId) && !branches) for (const id of reaching([sourceId])) excluded.add(id)
  if (branches && replacedTargets) {
    // Deleting the last exit from a counted loop can make every branch
    // return to the counter. A variable change no longer lets it exit.
    const other = new Set(branches.filter((id) => !replacedTargets.has(id)))
    if (other.size < 2)
      for (const id of reaching([sourceId])) if (!other.size || other.has(id)) excluded.add(id)
  }

  // A condition followed only by messages and the same condition will take
  // the same branch again. A variable update can make the next test differ.
  if ((immediate.has(sourceId) || branches) && !mutating.has(sourceId)) {
    const stable = reaching([sourceId], true)
    for (const id of stable) excluded.add(id)
    if (!branches) {
      const tests: string[] = []
      for (const [id, exits] of decisions) if (exits.some((v) => stable.has(v))) tests.push(id)
      for (const id of reaching(tests, true)) excluded.add(id)
    }
  }
  const present = new Set(blocks.map((b) => b.id))
  return new Map([...options].filter(([id]) => present.has(id) && !excluded.has(id)))
}

// Proposals and existing graphs can bypass the picker. Report each forced
// cycle once, at an editable step rather than at its entry command.
export function routingIssues(
  blocks: WorkflowBlockDto[],
  locale: Locale,
): Omit<Issue, 'workflowId'>[] {
  const { entries, immediate, decisions, reaching } = transitions(blocks)
  for (const [id, exits] of decisions) {
    if (immediate.has(id)) continue
    const stable = reaching([id], true)
    if (exits.some((v) => stable.has(v))) immediate.set(id, id)
  }
  const t = translate(locale)
  const issues: Omit<Issue, 'workflowId'>[] = []
  const seen = new Set<string>()
  for (const start of immediate.keys()) {
    const path = new Set<string>()
    let id = start
    while (id && !seen.has(id) && immediate.has(id)) {
      seen.add(id)
      path.add(id)
      id = immediate.get(id)!
    }
    if (!path.has(id)) continue
    const cycle = [...path]
    const members = cycle.slice(cycle.indexOf(id))
    issues.push({
      blockId: members.find((b) => !entries.has(b)) ?? id,
      severity: 'error',
      message: t(
        'Этот переход зацикливает сценарий. Выберите другой блок или добавьте ожидание ответа.',
        'This path creates a loop. Choose a different step or wait for a reply.',
      ),
    })
  }
  return issues
}
