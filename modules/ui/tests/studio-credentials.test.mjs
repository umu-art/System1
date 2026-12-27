import assert from 'node:assert/strict'
import path from 'node:path'
import test from 'node:test'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createElement as h } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { createServer } from 'vite'
import { Configuration, WorkflowApi } from 's1-ui-api'
import { credentialNames, createCredential } from '../src/studio/scenarios/blocks/credentials.ts'
import {
  decodeWeb,
  emptyWeb,
  requestOrigin,
  webMetadata,
} from '../src/studio/scenarios/blocks/web.ts'

const origin = 'https://api.example.com'
const other = origin + ':9443'
const sample = 'made-up-test-value'
const names = [
  { origin, name: 'books' },
  { origin: other, name: 'restricted' },
  { origin, name: 'api_key' },
]

function form(name, value = sample) {
  const data = new FormData()
  data.set('name', name)
  data.set('secret', value)
  return data
}

function mockApi(list = async () => names) {
  const saves = []
  const reads = []
  const api = {
    listHttpCredentials(params, options) {
      reads.push({ params, options })
      return list()
    },
    async saveHttpCredentials(params, options) {
      saves.push({ params, options })
    },
  }
  return { api, saves, reads }
}

test('API selector uses the exact HTTPS destination, including non-default ports and path templates', () => {
  assert.equal(requestOrigin('https://API.Example.COM:443/books/{book_id}?mode=all'), origin)
  assert.equal(requestOrigin(other + '/x'), other)
  assert.deepEqual(credentialNames(names, origin), ['api_key', 'books'])
  assert.deepEqual(credentialNames(names, other), ['restricted'])
  assert.deepEqual(credentialNames(names, 'https://other.example.com'), [])
  for (const url of [
    '',
    'http://api.example.com',
    'https://user@api.example.com',
    origin + '?token=x',
    origin + '#section',
  ]) {
    assert.equal(requestOrigin(url), '')
  }
})

test('creation writes a single service key and returns only its name to the graph', async () => {
  const { api, reads, saves } = mockApi()
  const signal = new AbortController().signal
  const result = await createCredential(api, 's', origin, form(' restricted '), signal)
  assert.deepEqual(result, { ok: true, name: 'restricted' })
  const options = { signal, cache: 'no-store', redirect: 'error' }
  assert.deepEqual(reads, [{ params: { serviceId: 's' }, options }])
  assert.deepEqual(saves, [
    {
      params: {
        serviceId: 's',
        httpCredentialSettings: { origin, values: { restricted: sample } },
      },
      options,
    },
  ])

  const draft = emptyWeb('create', 'ready')
  draft.request.url = origin
  draft.request.method = 'POST'
  draft.request.body = 'form'
  draft.poll.enabled = true
  draft.poll.request.url = origin + '/status'
  const header = {
    group: 'headers',
    name: 'Authorization',
    mode: 'secret',
    value: result.name,
    prefix: 'Bearer ',
  }
  const token = { group: 'body', name: 'token', mode: 'secret', value: result.name, prefix: '' }
  draft.request.params.push(header, token)
  draft.poll.request.params.push({ ...token, group: 'query' })
  const { http, poll } = webMetadata(draft)
  assert.deepEqual(http.headers.Authorization, { $secret: 'restricted', prefix: 'Bearer ' })
  assert.deepEqual(http.body.value.token, { $secret: 'restricted' })
  assert.deepEqual(poll.request.query.token, { $secret: 'restricted' })
  assert.ok(!JSON.stringify({ http, poll }).includes(sample))
  assert.deepEqual(decodeWeb('create', http, poll).request.params, [header, token])
})

test('the generated client sends only the supplied value to the selected service and origin', async () => {
  const requests = []
  const api = new WorkflowApi(
    new Configuration({
      basePath: '',
      fetchApi: async (url, options) => {
        requests.push({ url, method: options.method, body: options.body })
        if (options.method === 'GET') return Response.json(names)
        return new Response(null, { status: 204 })
      },
    }),
  )
  const url = '/api/workflow-engine/services/s/http-credentials'
  const signal = new AbortController().signal
  const result = await createCredential(api, 's', origin, form('invoices'), signal)
  assert.deepEqual(result, { ok: true, name: 'invoices' })
  assert.deepEqual(requests, [
    { url, method: 'GET', body: undefined },
    {
      url,
      method: 'PUT',
      body: JSON.stringify({ origin, values: { invoices: sample } }),
    },
  ])
})

test('creation rechecks for duplicates and never writes on a failed or interrupted check', async () => {
  const { api, saves } = mockApi()
  const controller = new AbortController()
  const run = (api) => createCredential(api, 's', origin, form('api_key'), controller.signal)
  assert.deepEqual(await run(api), { ok: false, issues: { name: 'duplicate' } })
  assert.deepEqual(saves, [])
  for (const read of [
    async () => {
      throw new Error('offline')
    },
    async () => null,
    async () => {
      controller.abort()
      return []
    },
  ]) {
    const mock = mockApi(read)
    await assert.rejects(run(mock.api))
    assert.deepEqual(mock.saves, [])
  }
})

test('invalid names and values fail before the network call without echoing the secret', async () => {
  const { api, reads, saves } = mockApi()
  const missing = new FormData()
  missing.set('name', 'invoices')
  const signal = new AbortController().signal
  assert.deepEqual(await createCredential(api, 's', origin, missing, signal), {
    ok: false,
    issues: { secret: 'secretRequired' },
  })
  for (const data of [
    form('Bad'),
    form('a'.repeat(65)),
    form('a', ''),
    form('a', 'x\n'),
    form('a', 'я'.repeat(1025)),
  ]) {
    const result = await createCredential(api, 's', origin, data, signal)
    assert.equal(result.ok, false)
    assert.ok(!JSON.stringify(result).includes(sample))
  }
  assert.deepEqual(reads, [])
  assert.deepEqual(saves, [])
})

test('Studio distinguishes available, absent and moved secrets in both languages', async (t) => {
  const root = path.resolve(import.meta.dirname, '..')
  const vite = await createServer({
    root,
    configFile: false,
    appType: 'custom',
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    resolve: { alias: { '@': path.join(root, 'src') } },
    optimizeDeps: { noDiscovery: true, include: [] },
  })
  const old = Object.getOwnPropertyDescriptor(globalThis, 'localStorage')
  const client = new QueryClient()
  t.after(async () => {
    await vite.close()
    client.clear()
    if (old) Object.defineProperty(globalThis, 'localStorage', old)
    else delete globalThis.localStorage
  })
  const { LocaleProvider } = await vite.ssrLoadModule('/src/studio/locale.tsx')
  const { CredentialField } = await vite.ssrLoadModule(
    '/src/studio/scenarios/blocks/CredentialField.tsx',
  )
  const { BlockContext } = await vite.ssrLoadModule('/src/studio/scenarios/blocks/fields.tsx')
  client.setQueryData(['studio', 'http-credentials', 's'], names)
  client.setQueryData(['studio', 'http-credentials', 'other'], [])
  function render(url, value = '', serviceId = 's') {
    const field = h(CredentialField, { url, value, onChange: () => {} })
    const withService = h(BlockContext.Provider, { value: { serviceId } }, field)
    return renderToStaticMarkup(
      h(QueryClientProvider, { client }, h(LocaleProvider, {}, withService)),
    )
  }
  for (const locale of ['ru', 'en']) {
    const ru = locale === 'ru'
    Object.defineProperty(globalThis, 'localStorage', {
      value: { getItem: () => locale },
      configurable: true,
    })
    const ready = render(origin + '/books/{id}')
    assert.match(ready, ru ? /Выберите секрет/ : /Choose a secret/)
    assert.match(ready, ru ? /Создать/ : /Create/)
    assert.doesNotMatch(ready, /restricted/)
    const moved = render(other, 'books')
    assert.match(moved, ru ? /нет такого секрета/ : /secret is missing/)
    assert.match(moved, /books/)
    assert.match(render(origin, '', 'other'), ru ? /Секретов пока нет/ : /No secrets yet/)
    assert.match(render(''), ru ? /Сначала укажите HTTPS-адрес/ : /Enter an HTTPS URL first/)
  }
})
