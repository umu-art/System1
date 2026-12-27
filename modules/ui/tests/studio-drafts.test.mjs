import assert from 'node:assert/strict'
import { createHash } from 'node:crypto'
import test from 'node:test'
import { QueryClient } from '@tanstack/react-query'
import { draftStorage } from '../src/studio/scenarios/draftStorage.ts'
import { pack, prefix, unpack } from '../src/studio/scenarios/drafts.ts'
import { createBlock, edit, keyOf } from '../src/studio/scenarios/lifecycle.ts'

const id = crypto.randomUUID()
const otherId = crypto.randomUUID()
const graph = (text) => [
  createBlock('command', 'start', { command: '/order', next: 'msg' }),
  createBlock('send_message', 'msg', { text }),
]
const base = graph('published')
const draft = (text, old = base) => edit(undefined, old, graph(text))
const root = prefix('me', 'one')
const tick = () => new Promise((resolve) => setImmediate(resolve))

function browser(t) {
  const cleanup = []
  t.after(() => cleanup.forEach((fn) => fn()))
  const records = new Map()
  const events = new EventTarget()
  const storage = {
    get length() {
      return records.size
    },
    key: (i) => [...records.keys()][i] ?? null,
    getItem: (key) => records.get(key) ?? null,
    setItem: (key, value) => {
      records.set(key, value)
    },
    removeItem: (key) => {
      records.delete(key)
    },
  }
  for (const [property, value] of [
    ['localStorage', storage],
    ['window', events],
    ['navigator', { locks: { request: (_, fn) => Promise.resolve().then(fn) } }],
  ]) {
    const old = Object.getOwnPropertyDescriptor(globalThis, property)
    Object.defineProperty(globalThis, property, { configurable: true, value })
    t.after(() => {
      if (old) Object.defineProperty(globalThis, property, old)
      else delete globalThis[property]
    })
  }
  async function tab(user = 'me', service = 'one', live = new Map([[id, base]])) {
    const client = new QueryClient()
    let damaged = false
    const library = draftStorage(client, user, service, (error) => {
      damaged = error
    })
    const close = library.listen(live)
    cleanup.push(() => {
      close()
      client.clear()
    })
    await tick()
    return {
      ...library,
      client,
      close,
      entry: (workflow = id) => client.getQueryData(library.key)?.get(workflow),
      damaged: () => damaged,
    }
  }
  async function sync(key) {
    events.dispatchEvent(Object.assign(new Event('storage'), { key }))
    await tick()
  }
  return { records, storage, tab, sync }
}

test('drafts persist across reload and browser restart, scoped by owner and service', async (t) => {
  const { tab } = browser(t)
  const first = await tab()
  const mine = draft('edited')
  await first.write(id, mine)
  await first.write(otherId, draft('new', null))
  assert.equal(first.entry().status, 'device')
  first.close()
  const restored = await tab()
  assert.deepEqual(restored.currentDraft(id).blocks, mine.blocks)
  assert.deepEqual(restored.currentDraft(id).base, base)
  assert.equal(restored.currentDraft(otherId).base, null)
  assert.equal((await tab('other')).entry(), undefined)
  assert.equal((await tab('me', 'another')).entry(), undefined)
  assert.notEqual(prefix('a:b', 'c'), prefix('a', 'b:c'))
})

test('discard and publish cancel in-flight packing without resurrecting discarded revisions', async (t) => {
  const { tab, records } = browser(t)
  const first = await tab()
  await first.write(id, draft('original'))
  await first.write(otherId, draft('other'))
  for (const action of ['discard', 'publish']) {
    const edit = draft(action)
    const saving = first.write(id, edit)
    assert.equal(first.entry().status, 'saving')
    if (action === 'discard') await first.write(id, null)
    else await first.published(id, edit)
    await saving
    assert.equal(records.has(root + id), false)
    assert.equal(first.entry(), undefined)
    assert.ok((await tab()).entry(otherId))
  }
})

test('a release refreshes the other tab and cannot clear an edit made after submission', async (t) => {
  const { tab, records, sync } = browser(t)
  const first = await tab()
  const sent = draft('sent')
  await first.write(id, sent)
  const second = await tab()
  const key = ['studio', 'me', 'one', 'scenarios', id]
  second.client.setQueryData(key, base)
  const newer = draft('newer')
  await second.write(id, newer)
  assert.equal(first.currentDraft(id), undefined)
  await first.published(id, sent)
  assert.ok(records.has(root + id))
  await sync(root + 'published')
  assert.equal(second.client.getQueryState(key).isInvalidated, true)
  assert.equal(second.currentDraft(id), newer)
  assert.deepEqual(first.currentDraft(id).blocks, newer.blocks)
  await second.published(id, newer)
  await sync(root + 'published')
  assert.equal(first.entry(), undefined)
  const reloaded = await tab()
  assert.equal(reloaded.entry(), undefined)
  assert.equal(reloaded.damaged(), false)
  assert.equal(reloaded.client.getQueryData(reloaded.key).size, 0)
})

test('another tab can update and discard the shared device draft without disturbing unrelated drafts', async (t) => {
  const { tab, sync } = browser(t)
  const first = await tab()
  const second = await tab()
  await first.write(id, draft('edited'))
  await second.write(otherId, draft('unrelated'))
  await sync(root + id)
  assert.deepEqual(second.currentDraft(id).blocks, graph('edited'))
  await first.write(id, null)
  await sync(root + id)
  assert.equal(second.entry(), undefined)
  assert.ok(second.entry(otherId))
})

test('a stale writer cannot overwrite a newer revision before its storage event arrives', async (t) => {
  const { tab, sync } = browser(t)
  const left = await tab()
  const right = await tab()
  await left.write(id, draft('left'))
  const newer = draft('right')
  await right.write(id, newer)
  await sync(root + id)
  assert.equal(right.entry().status, 'memory')
  assert.equal(right.currentDraft(id), newer)
  assert.deepEqual((await tab()).currentDraft(id).blocks, graph('left'))
})

test('when storage fills up, keep the latest edit in memory and the previous recovery intact', async (t) => {
  const { tab, storage } = browser(t)
  const page = await tab()
  await page.write(id, draft('safe'))
  storage.setItem = () => {
    throw Error('quota')
  }
  const change = draft('more')
  await page.write(id, change)
  assert.equal(page.entry().status, 'memory')
  assert.equal(page.currentDraft(id), change)
  assert.deepEqual((await tab()).currentDraft(id).blocks, graph('safe'))
  await page.write(id, null)
  assert.equal((await tab()).entry(), undefined)
})

test('old request references still resolve against their original and upgrade on save', async () => {
  const call = createBlock('http', 'api', {
    method: 'GET',
    url: 'https://api.example.com/orders',
    headers: { 'X-Language': 'en' },
  })
  const ref = {
    id: call.id,
    type: call.type,
    digest: createHash('sha256').update(keyOf(call)).digest('hex'),
  }
  const auth = { $secret: 'billing', prefix: 'Bearer ' }
  const changes = { headers: { 'X-Language': null, Authorization: auth }, timeout_ms: 30000 }
  const legacy = { base: [ref], blocks: [{ ...ref, changes }] }
  const other = createBlock('http', 'api', { method: 'GET', url: 'https://api.example.com/items' })
  assert.deepEqual((await unpack(legacy, [other])).missing, ['api'])
  const restored = await unpack(legacy, [call])
  assert.deepEqual(restored.missing, [])
  assert.deepEqual(restored.draft.base, [call])
  assert.deepEqual(JSON.parse(restored.draft.blocks[0].metadata), {
    method: 'GET',
    url: 'https://api.example.com/orders',
    headers: { Authorization: auth },
    timeout_ms: 30000,
  })
  assert.deepEqual(await unpack(pack(restored.draft), [other]), restored)
})

test('drafts preserve literal content and raw metadata regardless of field names or block type', async () => {
  const blocks = [
    createBlock('set_value', 'a', { ref: 'input.accessToken', value: 'text' }),
    createBlock('set', 'b', { assign: [{ var: 'state.apiKey', value: 'text' }] }),
    createBlock('send_message', 'c', { text: 'https://example.org/invite/123?from=chat' }),
    createBlock('component', 'd', { settings: { data: 'text' } }),
    { id: 'e', type: 'http', metadata: '{"body":{"id":9007199254740993},"x":1,"x":2}' },
  ]
  const saved = pack(edit(undefined, null, blocks))
  assert.deepEqual((await unpack(saved, null)).draft.blocks, blocks)
})

test('reject malformed records and duplicate block ids', async () => {
  for (const metadata of ['bad data', 'null', 'false', '[]', null, {}]) {
    const block = { id: 'a', type: 'send_message', metadata }
    assert.throws(() => pack({ base: null, blocks: [block] }))
    await assert.rejects(unpack({ base: null, blocks: [block] }, null))
  }
  await assert.rejects(unpack({ base: null, blocks: [base[0], base[0]] }, null))
})

test('opening a workspace after a release in another tab refreshes previously cached graphs', async (t) => {
  const { tab } = browser(t)
  const publisher = await tab()
  const sent = draft('publish this')
  await publisher.write(id, sent)
  const reading = await tab()
  const key = ['studio', 'me', 'one', 'scenarios', id]
  reading.client.setQueryData(key, base)
  reading.close()
  await publisher.published(id, sent)
  assert.equal(reading.client.getQueryState(key).isInvalidated, false)
  const opened = reading.listen(new Map([[id, base]]))
  await tick()
  assert.equal(reading.client.getQueryState(key).isInvalidated, true)
  assert.equal(reading.entry(), undefined)
  opened()
})

test('a stale tab cannot clear a revert that happens to match its cached graph', async (t) => {
  const { tab, sync, records } = browser(t)
  const stale = await tab()
  const current = graph('changed on server')
  const recent = await tab('me', 'one', new Map([[id, current]]))
  await recent.write(id, edit(undefined, current, base))
  await sync(root + id)
  assert.ok(records.has(root + id))
  assert.deepEqual(stale.currentDraft(id).base, current)
  assert.deepEqual((await tab('me', 'one', new Map([[id, current]]))).currentDraft(id).blocks, base)
})
