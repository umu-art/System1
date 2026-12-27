import type { Locale } from '../locale'
import { ports, redirect, type GraphData, type Port } from './lifecycle.ts'
import { readJSON } from './blocks/shared.ts'
import { largeBlocks, needsQuestionEnd, questionEnd } from './blocks/model.ts'
import type { project } from './projection.ts'
import { filterTargets } from './routing.ts'

type Graph = NonNullable<ReturnType<typeof project>>
type Join = {
  entry: string
  inputs: Port[]
  exits: string[]
  automatic?: string
  ends?: Map<string, GraphData[number]>
}

function connect(blocks: GraphData, join: Join, to: string) {
  return join.inputs.reduce((data, input) => {
    const end = !to && join.ends?.get(input.source)
    return end ? redirect([...data, end], input, end.id) : redirect(data, input, to)
  }, blocks)
}

// Every incoming port will receive the same destination. It has to be safe
// for all of them, including when a previous join has changed the path back.
function allowed(blocks: GraphData, join: Join, targets: Graph['targets']) {
  const replaced = new Set(join.inputs.map((input) => input.target))
  for (const source of new Set(join.inputs.map((input) => input.source)))
    targets = filterTargets(blocks, source, targets, replaced)
  return targets
}

// Follow each entrance separately. Removing two unrelated blocks must not
// connect their predecessors to the same continuation.
export function planRemoval(
  data: GraphData,
  graph: Graph,
  picked: Iterable<string>,
  locale: Locale,
  types?: ReadonlySet<string>,
) {
  const nodes = new Set([...picked].filter((id) => graph.steps.has(id)))
  const removed = new Set([...nodes].flatMap((id) => graph.groups.get(id)?.ids ?? [id]))
  const keep = data.filter((b) => !removed.has(b.id))
  const joins = new Map<string, Join>()
  const owner = (id: string) => graph.container.get(id) ?? id
  let unsafe = !nodes.size
  for (const block of keep) {
    for (const input of ports(block, locale)) {
      if (!removed.has(input.target)) continue
      if (readJSON(block.metadata) === undefined) unsafe = true
      const entry = owner(input.target)
      const join = joins.get(entry) ?? { entry, inputs: [] as Port[], exits: [] as string[] }
      join.inputs.push(input)
      joins.set(entry, join)
    }
  }
  const options = new Map([...graph.targets].filter(([id]) => !removed.has(id)))
  let preview = keep
  for (const join of joins.values()) {
    const seen = new Set([join.entry])
    const exits = new Set<string>()
    for (const id of seen) {
      for (const p of graph.outgoing.get(id) ?? []) {
        if (nodes.has(owner(p.target))) seen.add(owner(p.target))
        else if (p.target && graph.targets.has(p.target)) exits.add(p.target)
      }
    }
    join.exits = [...exits]
    if (unsafe) continue
    const choices = allowed(preview, join, options)
    if (exits.size === 1 && choices.has(join.exits[0])) join.automatic = join.exits[0]
    // A temporary end is safe when nothing can follow. The release check
    // still requires a destination on commands, conditions and other waits.
    if (!exits.size || !choices.size) {
      const owners = join.inputs
        .map((p) => graph.container.get(p.source))
        .filter((id): id is string => !!id)
      // Some groups require an explicit destination, e.g. paid/cancelled.
      // Never split a surviving block into primitives just to detach an edge.
      if (!owners.length) join.automatic = ''
      else {
        // A wait or guard cannot be left with a missing target when the
        // last block following a question is deleted.
        for (const id of owners) {
          const group = graph.groups.get(id)
          if (
            types?.has('set') === false ||
            group?.draft.kind !== 'question' ||
            !needsQuestionEnd(group.draft)
          )
            continue
          const end = questionEnd(id)
          if (data.some((b) => b.id === end.id)) continue
          join.ends ??= new Map()
          join.ends.set(group.outputs[0].source, end)
        }
        const groups = largeBlocks(connect(data, join, ''), locale)
        if (owners.every((id) => groups.has(id))) join.automatic = ''
      }
    }
    if (join.automatic !== undefined) preview = connect(preview, join, join.automatic)
    else if (!choices.size) unsafe = true
  }
  const questions = [...joins.values()].filter((j) => j.automatic === undefined)
  return { nodes, removed, keep, joins, questions, options, unsafe }
}

export function removalOptions(
  plan: ReturnType<typeof planRemoval>,
  join: Join,
  answers: ReadonlyMap<string, string> = new Map(),
) {
  let blocks = plan.keep
  for (const other of plan.joins.values()) {
    if (other.entry === join.entry) continue
    const to = other.automatic ?? answers.get(other.entry)
    if (to !== undefined) blocks = connect(blocks, other, to)
  }
  return allowed(blocks, join, plan.options)
}

export function applyRemoval(plan: ReturnType<typeof planRemoval>, answers: Map<string, string>) {
  if (plan.unsafe) throw Error('Cannot edit incoming paths')
  let blocks = plan.keep
  for (const join of plan.joins.values()) {
    const to = join.automatic ?? answers.get(join.entry)
    if (
      to === undefined ||
      (join.automatic === undefined && !removalOptions(plan, join, answers).has(to))
    )
      throw Error('Choose a valid destination')
    blocks = connect(blocks, join, to)
  }
  return blocks
}
