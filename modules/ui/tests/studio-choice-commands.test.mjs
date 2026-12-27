import { test } from 'node:test'
import assert from 'node:assert/strict'
import {
  buildLargeBlock,
  chooseBranch,
  chooseWorkflow,
  draftContent,
  emptyLargeBlock,
  largeBlockError,
  largeBlocks,
  withChoiceOptions,
} from '../src/studio/scenarios/blocks/model.ts'
import {
  createBlock as step,
  metadata,
  inspectPlan,
  redirect,
  replaceBlocks,
  same,
} from '../src/studio/scenarios/lifecycle.ts'
import { project } from '../src/studio/scenarios/projection.ts'
import { planRemoval, applyRemoval } from '../src/studio/scenarios/deletion.ts'

const menuId = 'ticket.options'
const waitId = 'pending-approval'
const entry = step('command', 'entry', { scope: 'entry', command: '/tickets', next: menuId })
const receipt = step('send_message', 'receipt', { text: 'Confirmed!' })
const buttons = [
  { text: 'Schedule', command: '/hours' },
  { text: 'Confirm', command: '/approve' },
  { text: 'Find an office', command: '/locations' },
]
const menu = (overrides = {}) =>
  step('send_message', menuId, { text: 'Choose a time', buttons, next: waitId, ...overrides })
const wait = (overrides = {}) =>
  step('command', waitId, { scope: 'run', command: '/approve', next: receipt.id, ...overrides })
const blocks = [receipt, wait(), menu(), entry]
const meta = (rows, id) => metadata(rows.find((b) => b.id === id))

test('exact command menus preserve IDs, message version, files and every button without extra waits', () => {
  for (const syntaxVersion of [undefined, 1, 2]) {
    const data = [receipt, wait(), menu({ syntaxVersion, fileIds: { ref: 'input.files' } }), entry]
    for (const locale of ['ru', 'en']) {
      const view = project(data, locale)
      const group = view.groups.get(menuId)
      assert.equal(group.kind, 'choice')
      assert.deepEqual(group.ids, [menuId, waitId])
      assert.equal(view.steps.size, 3)
      assert.equal(view.steps.get(menuId).routes[0].alwaysLabel, true)
      assert.deepEqual(group.outputs, [
        { source: waitId, path: ['next'], target: 'receipt', label: 'Confirm' },
      ])
      assert.equal(largeBlockError(group.draft, data, group.ids, locale), '')
      const built = buildLargeBlock(group.draft, locale)
      assert.ok(same(data, replaceBlocks(data, group.ids, built.replacement)))
      assert.deepEqual(
        group.draft.options.map((o) => o.target),
        ['', 'receipt', ''],
      )
      assert.deepEqual(
        built.replacement.map((b) => b.type),
        ['send_message', 'command'],
      )
    }
  }
})

test('editing, reordering and rewiring a command menu never inserts external commands as graph destinations', () => {
  const { draft, ids } = largeBlocks(blocks).get(menuId)
  const next = { ...draft, options: draft.options.toReversed() }
  next.options[0] = { ...next.options[0], command: '/directory' }
  next.options[1] = { ...next.options[1], text: 'Approve', command: '/confirm' }
  assert.equal(largeBlockError(next, blocks, ids), '')
  const built = buildLargeBlock(next)
  assert.deepEqual(
    meta(built.replacement, menuId).buttons.map((b) => b.command),
    ['/directory', '/confirm', '/hours'],
  )
  assert.deepEqual(meta(built.replacement, waitId), {
    scope: 'run',
    command: '/confirm',
    next: receipt.id,
  })
  const changed = replaceBlocks(blocks, ids, built.replacement)
  const alternative = step('send_message', 'rescheduled', { text: 'New time' })
  const rewired = redirect([...changed, alternative], built.outputs[0], alternative.id)
  assert.equal(meta(rewired, waitId).next, alternative.id)
  assert.equal(largeBlocks(rewired).get(menuId).draft.options[1].target, alternative.id)
  const plan = planRemoval(blocks, project(blocks, 'en'), [menuId], 'en')
  assert.deepEqual([...plan.removed].sort(), [menuId, waitId].sort())
  assert.equal(meta(applyRemoval(plan, new Map()), entry.id).next, receipt.id)
})

test('ambiguous command menus, shared waits and unrepresented settings stay separate', () => {
  const shared = step('command', 'second', { command: '/direct', scope: 'entry', next: waitId })
  for (const variant of [
    [menu(), wait({ scope: 'entry' })],
    [menu(), wait({ command: '/other' })],
    [menu(), wait({ priority: 2 })],
    [menu(), wait({ next: 'missing' })],
    [menu(), wait(), shared],
    [menu({ buttons: [...buttons, { text: 'Site', url: 'https://example.com' }] }), wait()],
    [menu({ buttons: [...buttons, { text: 'Also confirm', command: '/approve' }] }), wait()],
    [
      menu({ buttons: [...buttons, { text: 'Unrecognised', command: '/other', extra: true }] }),
      wait(),
    ],
  ]) {
    assert.equal(largeBlocks([entry, ...variant, receipt]).has(menuId), false)
  }
})

test('mixed branches use local case indices and restore the authored command when switching back', () => {
  const options = buttons.map((b) => ({ ...b, value: '', target: receipt.id }))
  const external = chooseWorkflow(chooseWorkflow(options[1], '/offers'), '/contact')
  assert.deepEqual(chooseBranch(external, receipt.id), options[1])
  const draft = {
    ...emptyLargeBlock('choice', 'options'),
    mode: 'branch',
    text: 'Help',
    options: options.with(1, external),
  }
  const built = buildLargeBlock(draft)
  assert.equal(largeBlockError(draft, [receipt]), '')
  const condition = meta(built.replacement, draft.routeId)
  assert.deepEqual(
    condition.cases.map((c) => c.value),
    ['/hours', '/locations'],
  )
  assert.deepEqual(
    built.outputs.map((o) => o.path),
    [
      ['cases', 0, 'next'],
      ['cases', 1, 'next'],
    ],
  )
  assert.deepEqual(meta(built.replacement, draft.id).buttons[1], {
    text: 'Confirm',
    command: '/contact',
  })
  const restored = largeBlocks([...built.replacement, receipt]).get(draft.id)
  assert.equal(restored.draft.options[1].external, true)
  assert.equal(restored.draft.options[1].target, '')
  assert.equal(largeBlockError({ ...draft, options: [external] }, [receipt], [], 'en'), '')
  assert.match(
    largeBlockError({ ...draft, waitForCommand: true }, [receipt], [], 'en'),
    /one button/,
  )
  assert.match(
    largeBlockError({ ...draft, mode: 'save', variable: 'input.decision' }, [receipt], [], 'en'),
    /local choices/,
  )
})

test('an existing branch menu retains explicit run scope and omitted wait defaults', () => {
  const original = {
    ...emptyLargeBlock('choice', 'greeting'),
    mode: 'branch',
    text: 'Open now?',
    options: buttons.map((b) => ({ ...b, target: receipt.id, value: '' })),
  }
  const data = [...buildLargeBlock(original).replacement, receipt].map((b) =>
    b.id !== original.waitId
      ? b
      : step('wait_message', original.waitId, { scope: 'run', next: original.routeId }),
  )
  const group = largeBlocks(data).get(original.id)
  const updated = {
    ...group.draft,
    options: group.draft.options.with(1, chooseWorkflow(group.draft.options[1], '/map')),
  }
  assert.equal(largeBlockError(updated, data, group.ids), '')
  const rebuilt = buildLargeBlock(updated).replacement
  assert.deepEqual(meta(rebuilt, original.waitId), meta(data, original.waitId))
  assert.deepEqual(
    meta(rebuilt, original.routeId).cases.map((c) => c.value),
    ['/hours', '/locations'],
  )
})

test('an external button can become a second local route without losing the first command or other workflow links', () => {
  const office = step('send_message', menuId + '__check', { text: 'Office hours' })
  const data = [...blocks, office]
  const { draft, ids } = largeBlocks(data).get(menuId)
  const branch = chooseBranch(draft.options[0], office.id)
  const next = withChoiceOptions(draft, draft.options.with(0, branch))
  assert.equal(next.waitForCommand, undefined)
  assert.notEqual(next.routeId, office.id)
  assert.notEqual(branch.command, '/hours')
  assert.equal(largeBlockError(next, data, ids), '')
  const built = buildLargeBlock(next)
  const updated = replaceBlocks(data, ids, built.replacement)
  const graph = project(updated, 'en')
  assert.deepEqual(
    graph.groups.get(menuId).outputs.map((o) => [o.label, o.target]),
    [
      ['Schedule', office.id],
      ['Confirm', receipt.id],
    ],
  )
  assert.equal(graph.groups.get(menuId).draft.options[2].command, '/locations')
  assert.equal(graph.groups.get(menuId).draft.options[2].external, true)
  assert.deepEqual(meta(updated, waitId), { next: next.routeId, resetAfterReceive: true })
  assert.deepEqual(
    meta(updated, next.routeId).cases.map((c) => [c.value, c.next]),
    [
      [branch.command, office.id],
      ['/approve', receipt.id],
    ],
  )
  assert.equal(meta(updated, next.routeId).default, menuId)
  const rows = [
    { id: 'menu', live: updated },
    ...['/hours', '/locations'].map((command) => ({
      id: command,
      live: [step('command', 'entry', { command, scope: 'entry', next: receipt.id }), receipt],
    })),
  ]
  assert.deepEqual(inspectPlan(rows, new Set(['menu']), 'en'), [])
  const restored = withChoiceOptions(next, next.options.with(0, chooseWorkflow(branch, '/hours')))
  assert.equal(restored.waitForCommand, true)
  assert.equal(draftContent(restored), draftContent(draft))
  assert.notEqual(draftContent(next), draftContent(draft))
  assert.ok(same(data, replaceBlocks(data, ids, buildLargeBlock(restored).replacement)))
})

test('explicit custom commands, inline replies, removal, and normal wait menus retain their respective behavior', () => {
  const { draft, ids } = largeBlocks(blocks).get(menuId)
  const custom = chooseWorkflow(draft.options[0], '/custom', true)
  const manual = withChoiceOptions(draft, draft.options.with(0, custom))
  assert.equal(manual.waitForCommand, true)
  assert.equal(meta(buildLargeBlock(manual).replacement, menuId).buttons[0].command, '/custom')
  const inline = chooseBranch(custom, { id: 'reply', text: 'Ask the manager' })
  assert.equal(inline.customCommand, undefined)
  const next = withChoiceOptions(manual, manual.options.with(0, inline))
  assert.equal(largeBlockError(next, blocks, ids), '')
  assert.equal(meta(buildLargeBlock(next).replacement, 'reply').text, 'Ask the manager')
  const removed = withChoiceOptions(next, next.options.slice(1))
  assert.equal(removed.waitForCommand, true)
  assert.deepEqual(meta(buildLargeBlock(removed).replacement, waitId), metadata(wait()))
  const regular = { ...draft, waitForCommand: undefined }
  const two = withChoiceOptions(regular, next.options)
  assert.equal(withChoiceOptions(two, draft.options).waitForCommand, undefined)
})

test('removing the only local button keeps the other commands and never runs its target automatically', () => {
  const files = { ref: 'input.docs' }
  const data = [entry, menu({ syntaxVersion: 2, fileIds: files }), wait(), receipt]
  const { draft, ids } = largeBlocks(data).get(menuId)
  const next = withChoiceOptions(
    draft,
    draft.options.filter((o) => o.external),
  )
  assert.equal(largeBlockError(next, data, ids), '')
  const result = buildLargeBlock(next)
  assert.deepEqual(result.ids, [menuId])
  assert.deepEqual(result.outputs, [])
  const edited = replaceBlocks(data, ids, result.replacement)
  assert.ok(
    same(edited, [
      entry,
      step('send_message', menuId, {
        text: 'Choose a time',
        syntaxVersion: 2,
        fileIds: files,
        buttons: [buttons[0], buttons[2]],
      }),
      receipt,
    ]),
  )
  assert.equal(project(edited, 'en').steps.get(menuId).routes.length, 0)
  const reopened = largeBlocks(edited).get(menuId)
  assert.equal(reopened.kind, 'choice')
  assert.ok(reopened.draft.options.every((o) => o.external))
  assert.equal(largeBlockError(reopened.draft, edited, reopened.ids), '')
  assert.equal(draftContent(withChoiceOptions(next, draft.options)), draftContent(draft))
})

test('a terminal command button can still become a local branch after reopening, with no hidden state', () => {
  const terminal = menu({ next: undefined, buttons: [buttons[0]] })
  const occupied = ['__wait', '__check'].map((s) =>
    step('send_message', menuId + s, { text: 'Existing' }),
  )
  const data = [entry, terminal, receipt, ...occupied]
  const { draft, ids, next } = largeBlocks(data).get(menuId)
  assert.deepEqual(ids, [menuId])
  assert.deepEqual(next, { source: menuId, path: ['next'] })
  assert.ok(same([terminal], buildLargeBlock(draft).replacement))
  const branch = withChoiceOptions(draft, [chooseBranch(draft.options[0], receipt.id)])
  assert.equal(largeBlockError(branch, data, ids), '')
  const reopened = largeBlocks(replaceBlocks(data, ids, buildLargeBlock(branch).replacement)).get(
    menuId,
  )
  assert.equal(reopened.draft.options[0].target, receipt.id)
  assert.notEqual(reopened.draft.options[0].command, buttons[0].command)
  const follow = { ...draft, afterSend: receipt.id }
  assert.equal(largeBlockError(follow, data, ids), '')
  assert.deepEqual(meta(buildLargeBlock(follow).replacement, menuId), {
    ...metadata(terminal),
    next: receipt.id,
  })
  for (const message of [
    menu({ next: undefined, buttons: [{ text: 'Site', url: 'https://example.org' }] }),
    menu({ next: undefined, extra: true }),
    menu({ next: receipt.id }),
    menu({ next: 'missing' }),
  ]) {
    assert.equal(largeBlocks([entry, message, receipt]).has(menuId), false)
  }
})

test('deleting external buttons first preserves the exact wait until the last button goes', () => {
  const { draft, ids } = largeBlocks(blocks).get(menuId)
  const only = withChoiceOptions(draft, [draft.options[1]])
  assert.equal(largeBlockError(only, blocks, ids), '')
  const kept = buildLargeBlock(only).replacement
  assert.deepEqual(meta(kept, menuId).buttons, [buttons[1]])
  assert.deepEqual(meta(kept, waitId), metadata(wait()))
  const none = withChoiceOptions(only, [])
  assert.equal(largeBlockError(none, blocks, ids), '')
  assert.deepEqual(buildLargeBlock(none).replacement, [
    step('send_message', menuId, { text: 'Choose a time' }),
  ])
})

test('removing buttons from a saved or branching menu drops only unused wait, case and assignment steps', () => {
  for (const mode of ['branch', 'save']) {
    const original = {
      ...emptyLargeBlock('choice', menuId),
      mode,
      text: 'When?',
      variable: 'input.slot',
      next: mode === 'save' ? receipt.id : '',
      options: buttons.map((b) => ({
        ...b,
        target: mode === 'branch' ? receipt.id : '',
        value: '',
      })),
    }
    const data = [entry, ...buildLargeBlock(original).replacement, receipt]
    const { draft, ids } = largeBlocks(data).get(menuId)
    const one = withChoiceOptions(draft, draft.options.slice(-1))
    assert.equal(largeBlockError(one, data, ids), '')
    const reduced = replaceBlocks(data, ids, buildLargeBlock(one).replacement)
    assert.deepEqual(meta(reduced, menuId).buttons, [buttons[2]])
    assert.equal(largeBlocks(reduced).get(menuId).draft.mode, mode)
    const none = withChoiceOptions(one, [])
    assert.equal(largeBlockError(none, reduced, ids), '')
    const result = replaceBlocks(reduced, ids, buildLargeBlock(none).replacement)
    assert.ok(
      same(result, [
        entry,
        step('send_message', menuId, { text: 'When?', syntaxVersion: 2 }),
        receipt,
      ]),
    )
    const reference = step('send_message', 'uses-wait', {
      text: { ref: draft.waitId + '.result.text' },
    })
    assert.match(largeBlockError(none, [...reduced, reference], ids, 'en'), /not found/)
  }
})

test('deletion checks actual references, not a wait ID occurring in text or commands', () => {
  const data = [entry, menu({ next: 'a' }), step('command', 'a', metadata(wait())), receipt]
  const { draft, ids } = largeBlocks(data).get(menuId)
  const next = withChoiceOptions(
    draft,
    draft.options.filter((o) => o.external),
  )
  assert.equal(largeBlockError(next, data, ids), '')
  const shared = step('send_message', 'other', { text: 'Other', next: 'a' })
  assert.match(largeBlockError(next, [...data, shared], ids, 'en'), /internal step from other/)
})
