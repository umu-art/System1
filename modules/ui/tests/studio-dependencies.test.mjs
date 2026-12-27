import test from 'node:test'
import assert from 'node:assert/strict'
import { listDependencies, verifyDependencies } from '../src/studio/scenarios/dependencies.ts'

const userId = crypto.randomUUID()
const serviceId = crypto.randomUUID()
const signal = new AbortController().signal
const origin = 'https://api.example.invalid'
const scope = { userId, serviceId, locale: 'ru', signal }
const block = (type, metadata, id = type) => ({ type, id, metadata: JSON.stringify(metadata) })
const request = (overrides) =>
  block('http', {
    url: origin + '/PRIVATE?tenant=PRIVATE',
    method: 'POST',
    response: { type: 'json' },
    ...overrides,
  })
const reference = (name) => ({ $secret: name })
const key = (name = 'provider', address = origin) => ({ name, origin: address })
const invoice = block('create_invoice', { amount: { value: '10.00', currency: 'RUB' } })
const call = request({ headers: { Authorization: reference('provider') } })

function reader({ test = false, credentials = [], definitions = [], fail = {} } = {}) {
  const calls = []
  function service(method, value) {
    return async (params, opts) => {
      calls.push({ method, params, opts })
      if (fail[method]) throw { response: { status: fail[method] }, message: 'PRIVATE' }
      return value
    }
  }
  return {
    calls,
    salesApi: {
      getSalesConnection: service('store', {
        test,
        shopId: 'PRIVATE',
        returnUrl: origin + '/PRIVATE',
      }),
    },
    workflowsApi: { listHttpCredentials: service('keys', credentials) },
    workflowBlocksApi: {
      getWorkflowManifest: service('manifest', {
        components: definitions.map((d) => JSON.stringify(d)),
      }),
    },
  }
}

test('an interrupted verification cannot report a successful payment check', async () => {
  const api = reader()
  const issues = await verifyDependencies(
    { ...scope, blocks: [invoice], signal: AbortSignal.abort() },
    api,
  )
  assert.deepEqual(
    issues.map((item) => item.severity),
    ['error'],
  )
  assert.deepEqual(api.calls, [])
})

test('normal workflows, payment waits, literal text and CEL do not cause service lookups', async () => {
  const api = reader()
  const blocks = [
    block('send_message', { text: '$secret' }),
    block('wait_payment', { paymentId: { ref: 'existing.result.paymentId' } }),
    request({ body: { type: 'json', value: [{ $cel: 'event.text' }, '{"$secret":"PRIVATE"}'] } }),
  ]
  assert.deepEqual(await verifyDependencies({ ...scope, blocks }, api), [])
  assert.deepEqual(api.calls, [])
})

test('finds actual references in headers, query, poll_http, nested JSON, form and multipart fields', () => {
  const blocks = [
    request({
      url: 'https://Api.Example.Invalid:443/a/PRIVATE?tenant=PRIVATE',
      headers: { Authorization: { ...reference('provider'), prefix: 'PRIVATE' }, other: 'PRIVATE' },
      query: { tenant: reference('provider') },
      body: { type: 'json', value: [{ info: { auth: reference('body_key') } }, '$secret'] },
    }),
    block('poll_http', {
      request: { url: origin + ':8443/status', query: { token: reference('provider') } },
    }),
    request({ body: { type: 'form', value: { auth: reference('form') } } }),
    request({
      body: {
        type: 'multipart',
        value: { fields: { api: reference('upload') }, files: [{ $cel: 'event.fileIds' }] },
      },
    }),
    request({ body: { type: 'file', value: { $cel: 'steps.ask.result.fileIds[0]' } } }),
  ]
  const deps = listDependencies(blocks)
  assert.equal(deps.invalid, false)
  assert.deepEqual(deps.credentials, [
    key(),
    key('body_key'),
    key('provider', origin + ':8443'),
    key('form'),
    key('upload'),
  ])
  assert.doesNotMatch(JSON.stringify(deps), /PRIVATE/)
})

test('only matching origin and name pass; names and hosts are safe to report', async () => {
  const blocks = [call, invoice]
  const api = reader({ credentials: [key('other'), key('provider', origin + ':8443')] })
  const issues = await verifyDependencies({ ...scope, blocks }, api)
  assert.deepEqual(
    issues.map((i) => i.severity),
    ['error'],
  )
  assert.match(issues[0].message, /provider.*example.invalid/)
  assert.doesNotMatch(JSON.stringify(issues), /PRIVATE/)
  assert.deepEqual(
    api.calls.map((call) => call.method),
    ['keys', 'store'],
  )
  for (const c of api.calls) {
    assert.deepEqual(c.params, { serviceId })
    assert.equal(c.opts.signal, signal)
    assert.equal(c.opts.cache, 'no-store')
  }
})

test('configured payment and API credentials require no extra confirmation', async () => {
  const api = reader({ test: true, credentials: [key()] })
  const blocks = [request({ query: { key: reference('provider') } }), invoice, invoice]
  const issues = await verifyDependencies({ ...scope, blocks, locale: 'en' }, api)
  assert.deepEqual(issues, [])
  assert.deepEqual(
    api.calls.map((c) => c.method),
    ['keys', 'store'],
  )
})

test('connection absent, access denied and unavailable storage do not report success or expose server details', async () => {
  for (const code of [401, 403, 404, 503]) {
    const api = reader({ fail: { keys: code, store: code } })
    const issues = await verifyDependencies({ ...scope, blocks: [invoice, call] }, api)
    assert.deepEqual(
      issues.map((i) => i.severity),
      ['error', 'error'],
    )
    assert.doesNotMatch(JSON.stringify(issues), /PRIVATE/)
  }
})

test('invalid raw references and malformed metadata do not produce credentials or leak values', async () => {
  for (const b of [
    request({ headers: { bad: reference('PRIVATE') } }),
    request({ url: 'https://user:PRIVATE@api.example.invalid', query: { key: reference('name') } }),
    request({ url: 'http://api.example.invalid', query: { key: reference('name') } }),
    request({ body: { type: 'json', value: { $secret: 'name', extra: 'PRIVATE' } } }),
    { ...call, metadata: 'PRIVATE' },
  ]) {
    const api = reader()
    assert.equal(listDependencies([b]).invalid, true)
    const issues = await verifyDependencies({ ...scope, blocks: [b] }, api)
    assert.equal(issues[0].severity, 'error')
    assert.doesNotMatch(JSON.stringify(issues), /PRIVATE/)
    assert.deepEqual(api.calls, [])
  }
})

const definition = {
  name: 'confirm',
  version: 2,
  entry: 'api',
  ports: ['done'],
  settings: {
    provider: { block: 'api', field: '/url', default: origin + '/PRIVATE' },
    token: { block: 'api', field: '/body/value/0/a~1b~0c', default: reference('provider') },
  },
  blocks: [
    {
      id: 'api',
      type: 'http',
      metadata: {
        url: 'https://overridden.invalid',
        body: { type: 'json', value: [{ 'a/b~c': reference('overridden') }] },
        on: { success: 'checkout' },
      },
    },
    { id: 'checkout', type: 'create_invoice', metadata: { next: '@done' } },
  ],
}

test('component settings and defaults resolve JSON pointers per instance without editing metadata', () => {
  const one = block('component', {
    definition,
    settings: { provider: origin + ':8443/PRIVATE', token: reference('custom') },
  })
  const two = block('confirm', { version: 2 })
  const before = JSON.stringify([one, two])
  const result = listDependencies([two, one])
  assert.equal(result.invalid, false)
  assert.equal(result.sales, true)
  assert.deepEqual(result.credentials, [key(), key('custom', origin + ':8443')])
  assert.deepEqual(result.missingComponents, [])
  assert.equal(JSON.stringify([one, two]), before)
})

test('service-scoped component versions are resolved before key and shop lookups', async () => {
  const nested = {
    name: 'outer',
    version: 1,
    entry: 'inner',
    blocks: [{ type: 'confirm', id: 'inner', metadata: { version: 2 } }],
  }
  const blocks = [block('outer', { version: 1 })]
  const unrelated = {
    name: 'other',
    version: 2,
    entry: 'x',
    blocks: [
      {
        id: 'x',
        type: 'http',
        metadata: { url: origin, headers: { key: reference('unrelated') } },
      },
    ],
  }
  const api = reader({ definitions: [nested, definition, unrelated], credentials: [key()] })
  assert.deepEqual(listDependencies(blocks).missingComponents, ['outer@1'])
  const issues = await verifyDependencies({ ...scope, blocks }, api)
  assert.deepEqual(
    api.calls.map((call) => call.method),
    ['manifest', 'keys', 'store'],
  )
  assert.deepEqual(api.calls[0].params, { userId, serviceId })
  assert.deepEqual(issues, [])
})

test('missing, inaccessible, cyclic components and invalid pointers block verification', async () => {
  const blocks = [block('outer', { version: 1 })]
  const bad = {
    ...definition,
    settings: { bad: { block: 'api', field: '/missing/items', default: 1 } },
  }
  assert.equal(listDependencies([block('component', { definition: bad })]).invalid, true)
  const loop = {
    name: 'outer',
    version: 1,
    blocks: [{ id: 'x', type: 'outer', metadata: { version: 1 } }],
  }
  for (const api of [
    reader(),
    reader({ fail: { manifest: 503 } }),
    reader({ definitions: [loop] }),
  ]) {
    const issues = await verifyDependencies({ ...scope, blocks }, api)
    assert.equal(issues[0].severity, 'error')
    assert.deepEqual(
      api.calls.map((x) => x.method),
      ['manifest'],
    )
  }
})

test('Publication checks literal files once, without resolving private reply or future API references', async () => {
  const id = crypto.randomUUID()
  const input = {
    ...scope,
    blocks: [
      block('send_message', { fileIds: [id, { ref: 'request.result.body.id' }] }, 'one'),
      block('send_message', { fileIds: [id] }, 'two'),
      block('send_message', { fileIds: { ref: 'reply.result.fileIds' } }, 'three'),
    ],
  }
  let calls = 0
  const api = reader()
  api.filesApi = {
    getFile: async (params, opts) => {
      calls++
      assert.deepEqual(params, { serviceId, id })
      assert.equal(opts.signal, signal)
      return { serviceId, id }
    },
  }
  assert.deepEqual(await verifyDependencies(input, api), [])
  assert.equal(calls, 1)
  api.filesApi.getFile = async () => {
    throw { response: { status: 404 } }
  }
  const [issue] = await verifyDependencies(input, api)
  assert.equal(issue.blockId, 'one')
  assert.equal(issue.severity, 'error')
  assert.ok(!issue.message.includes(id))
  api.filesApi.getFile = async () => ({ id, serviceId, dialogId: 'private' })
  assert.equal((await verifyDependencies(input, api))[0].severity, 'error')
})
