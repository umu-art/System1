import assert from 'node:assert/strict'
import test from 'node:test'
import { QueryClient } from '@tanstack/react-query'
import { createCredential } from '../src/studio/scenarios/blocks/credentials.ts'
import {
  buildLargeBlock,
  emptyLargeBlock,
  largeBlockError,
  largeBlocks,
} from '../src/studio/scenarios/blocks/model.ts'
import { requestOrigin } from '../src/studio/scenarios/blocks/web.ts'
import { draftStorage } from '../src/studio/scenarios/draftStorage.ts'
import { createBlock, edit, metadata, replaceBlocks } from '../src/studio/scenarios/lifecycle.ts'

function browser(t) {
  const id = crypto.randomUUID()
  const cleanup = []
  t.after(() => cleanup.forEach((close) => close()))
  const records = new Map()
  const localStorage = {
    get length() {
      return records.size
    },
    key: (i) => [...records.keys()][i] ?? null,
    getItem: (key) => records.get(key) ?? null,
    setItem: (key, value) => records.set(key, value),
    removeItem: (key) => records.delete(key),
  }
  for (const [name, value] of Object.entries({ window: new EventTarget(), localStorage })) {
    const original = Object.getOwnPropertyDescriptor(globalThis, name)
    Object.defineProperty(globalThis, name, { configurable: true, value })
    t.after(() => {
      if (original) Object.defineProperty(globalThis, name, original)
      else delete globalThis[name]
    })
  }

  async function openDraft(live) {
    const client = new QueryClient()
    const { promise, resolve } = Promise.withResolvers()
    const storage = draftStorage(client, 'author', 'shop', resolve)
    const stop = storage.listen(new Map([[id, live]]))
    cleanup.push(() => {
      stop()
      client.clear()
    })
    assert.equal(await promise, false)
    return {
      close: stop,
      read: () => storage.currentDraft(id),
      async apply(blocks) {
        await storage.write(id, edit(storage.currentDraft(id), live, blocks))
        assert.equal(client.getQueryData(storage.key).get(id).status, 'device')
      },
    }
  }
  return { records, openDraft }
}

test('API edits and a later message edit survive a new publication without storing the service secret', async (t) => {
  const { records, openDraft } = browser(t)
  const origin = 'https://orders.example.test'
  const published = (path) => {
    const call = emptyLargeBlock('web', 'order', 'done')
    call.request.url = origin + path
    return [
      createBlock('command', 'start', { scope: 'entry', command: '/order', next: 'order' }),
      ...buildLargeBlock(call).replacement,
      createBlock('send_message', 'done', { text: 'Done' }),
    ]
  }
  const base = published('/v1/orders')
  const tab = await openDraft(base)
  const block = largeBlocks(base).get('order').draft
  const request = block.request
  request.url = origin + '/v2/orders?source=chat'
  request.method = 'POST'
  request.body = 'json'

  const secret = 'only-for-the-mock-credential-api'
  const form = new FormData()
  form.set('name', 'orders_key')
  form.set('secret', secret)
  const api = {
    listHttpCredentials: async () => [],
    saveHttpCredentials: t.mock.fn(async () => {}),
  }
  const selected = await createCredential(
    api,
    'shop',
    requestOrigin(request.url),
    form,
    new AbortController().signal,
  )
  assert.deepEqual(selected, { ok: true, name: 'orders_key' })
  assert.deepEqual(api.saveHttpCredentials.mock.calls[0].arguments[0].httpCredentialSettings, {
    origin,
    values: { orders_key: secret },
  })

  const param = (group, name, value, mode = 'text', prefix = '') => ({
    group,
    name,
    value,
    mode,
    prefix,
  })
  request.params.push(
    param('headers', 'Authorization', selected.name, 'secret', 'Bearer '),
    param('headers', 'X-Language', 'ru'),
    param('body', 'product', 'book'),
  )
  block.poll.enabled = true
  block.poll.request.url = origin + '/status/{id}'
  block.poll.request.params.push(param('path_params', 'id', 'steps.order.result.body.id', 'cel'))
  block.poll.successWhen = 'response.body.done == true'
  assert.equal(largeBlockError(block, base, ['order']), '')
  const { replacement } = buildLargeBlock(block)
  await tab.apply(replaceBlocks(base, ['order'], replacement))
  assert.ok(!JSON.stringify([...records]).includes(secret))

  const message = createBlock('send_message', 'done', {
    text: 'Order ready',
    buttons: [{ text: 'Details', url: origin + '/details?source=chat' }],
  })
  const blocks = replaceBlocks(tab.read().blocks, ['done'], [message])
  await tab.apply(blocks)
  assert.ok(!JSON.stringify([...records]).includes(secret))
  tab.close()

  const reopened = await openDraft(published('/v3/orders'))
  const restored = reopened.read()
  assert.deepEqual(restored.base, base)
  assert.deepEqual(restored.blocks, blocks)
  const http = metadata(restored.blocks.find((b) => b.type === 'http'))
  assert.deepEqual(http.headers.Authorization, { $secret: 'orders_key', prefix: 'Bearer ' })
  const editor = largeBlocks(restored.blocks).get('order').draft
  assert.equal(editor.request.url, request.url)
  assert.deepEqual(editor.request.params, request.params)
  assert.equal(editor.poll.enabled, true)
  assert.equal(editor.poll.request.url, block.poll.request.url)
  assert.deepEqual(editor.poll.request.params, block.poll.request.params)
  assert.equal(editor.poll.successWhen, block.poll.successWhen)
})
