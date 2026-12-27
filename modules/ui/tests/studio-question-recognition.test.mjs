import assert from 'node:assert/strict'
import test from 'node:test'
import { applyRemoval, planRemoval } from '../src/studio/scenarios/deletion.ts'
import { createBlock, metadata, replaceBlocks, same } from '../src/studio/scenarios/lifecycle.ts'
import { project } from '../src/studio/scenarios/projection.ts'
import {
  buildLargeBlock,
  largeBlockError,
  largeBlocks,
  newRule,
} from '../src/studio/scenarios/blocks/model.ts'

const trigger = createBlock('command', 'start', { command: '/book', scope: 'entry', next: 'city' })
const prompt = createBlock('send_message', 'city', { text: 'Where?', next: 'address.line-1' })
const wait = (props) => createBlock('wait_message', 'address.line-1', { next: 'receipt', ...props })
const receipt = createBlock('send_message', 'receipt', { text: 'Thank you!' })
const fields = (blocks, id) => metadata(blocks.find((b) => b.id === id))

function apply(blocks, group, patch) {
  const draft = { ...group.draft, ...patch }
  assert.equal(largeBlockError(draft, blocks, group.ids), '')
  return replaceBlocks(blocks, group.ids, buildLargeBlock(draft).replacement)
}

test('a prompt and a single reply keep arbitrary IDs, metadata, attachments and direct returns', () => {
  const edit = createBlock('send_message', 'adjust', { text: 'Correct it', next: 'address.line-1' })
  for (const [syntaxVersion, options] of [
    [undefined, { saveAs: 'postal_code' }],
    [1, { scope: 'run', priority: 0 }],
    [2, { priority: 7, resetAfterReceive: true, saveAs: 'a1' }],
    [2, {}],
  ]) {
    const ask = createBlock('send_message', 'city', {
      ...metadata(prompt),
      syntaxVersion,
      fileIds: [crypto.randomUUID()],
    })
    const data = [edit, receipt, wait(options), ask, trigger]
    const view = project(data, 'ru')
    const group = view.groups.get('city')
    assert.equal(group.kind, 'question')
    assert.deepEqual(group.ids, ['city', 'address.line-1'])
    assert.equal(group.draft.variable, options.saveAs ? 'input.' + options.saveAs : '')
    assert.deepEqual(group.draft.rules, [])
    assert.equal(group.draft.next, 'receipt')
    assert.equal(view.outgoing.get('adjust')[0].target, 'address.line-1')
    assert.equal(view.steps.get('adjust').routes[0].target, 'city')
    const updated = apply(data, group, { text: 'New address?' })
    const edited = createBlock('send_message', ask.id, { ...metadata(ask), text: 'New address?' })
    assert.ok(
      same(
        updated,
        data.map((b) => (b === ask ? edited : b)),
      ),
    )
  }
})

test('direct answers can be renamed, validated, and returned to an unguarded wait', () => {
  const data = [trigger, prompt, wait({ saveAs: 'place', priority: 5 }), receipt]
  const group = largeBlocks(data).get('city')
  const rule = { ...newRule('city'), message: 'Enter a name' }
  const changed = apply(data, group, { variable: 'input.region', rules: [rule] })
  const guarded = largeBlocks(changed).get('city')
  assert.equal(guarded.draft.rules.length, 1)
  assert.deepEqual(fields(changed, 'address.line-1'), {
    saveAs: 'region',
    priority: 5,
    next: guarded.draft.legacy.checkId,
  })
  assert.equal(fields(changed, rule.id).next, 'address.line-1')
  assert.ok(same(apply(changed, guarded, { rules: [], variable: 'input.place' }), data))
  const unnamed = apply(data, group, { variable: '' })
  assert.deepEqual(fields(unnamed, 'address.line-1'), { next: 'receipt', priority: 5 })
  assert.equal(largeBlocks(unnamed).get('city').draft.variable, '')
})

test('a separate business condition stays visible after a direct answer', () => {
  const route = createBlock('condition', 'city__check', {
    cases: [{ expr: 'input.region == "north"', next: 'north' }],
    default: 'receipt',
  })
  const north = createBlock('send_message', 'north', { text: 'Pickup only' })
  const data = [trigger, prompt, wait({ saveAs: 'region', next: route.id }), route, north, receipt]
  const view = project(data, 'en')
  const group = view.groups.get('city')
  assert.equal(group.draft.next, route.id)
  assert.equal(view.steps.get(route.id).type, 'condition')
  const checked = apply(data, group, { rules: [{ ...newRule('city'), message: 'Try again' }] })
  assert.deepEqual(fields(checked, route.id), metadata(route))
  assert.equal(largeBlocks(checked).get('city').draft.next, route.id)
  const plan = planRemoval(data, view, ['city'], 'en')
  assert.deepEqual([...plan.removed], ['city', 'address.line-1'])
  const removed = applyRemoval(plan, new Map())
  assert.equal(fields(removed, 'start').next, route.id)
  assert.deepEqual(fields(removed, route.id), metadata(route))
})

test('the original prompt owns the whole retry loop regardless of block order', () => {
  const retry = createBlock('send_message', 'again', {
    text: 'Your city?',
    syntaxVersion: 1,
    next: 'address.line-1',
  })
  const guard = createBlock('condition', 'guard', {
    cases: [{ expr: 'size(input.city) < 3', next: retry.id }],
    default: 'receipt',
  })
  const reply = wait({ saveAs: 'city', next: guard.id })
  const blocks = [retry, receipt, guard, reply, prompt, trigger]
  for (const data of [blocks, blocks.toReversed()]) {
    const groups = largeBlocks(data)
    assert.equal(groups.size, 1)
    const group = groups.get('city')
    assert.deepEqual(group.ids, ['city', reply.id, guard.id, retry.id])
    assert.equal(group.draft.rules[0].type, 'min')
    assert.ok(same(data, apply(data, group, {})))
  }
})

test('independent and persistent waits, unsupported settings and broken links stay separate', () => {
  for (const options of [
    { scope: 'entry' },
    { resetAfterReceive: false },
    { extra: 'unknown' },
    { priority: -1 },
    { saveAs: 'not.a.name' },
    { next: 'missing' },
    { next: 'city' },
  ]) {
    const data = [trigger, prompt, wait(options), receipt]
    assert.equal(largeBlocks(data).size, 0)
  }
  for (const options of [
    { buttons: [{ text: 'More info', command: '/info' }] },
    { text: { ref: 'input.address' } },
    { extra: true },
  ]) {
    const ask = createBlock('send_message', 'city', { ...metadata(prompt), ...options })
    assert.equal(largeBlocks([trigger, ask, wait({}), receipt]).size, 0)
  }
})
