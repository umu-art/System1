import assert from 'node:assert/strict'
import test from 'node:test'
import path from 'node:path'
import { createElement as h } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createServer } from 'vite'
import {
  buildLargeBlock,
  emptyLargeBlock,
  largeBlocks,
} from '../src/studio/scenarios/blocks/model.ts'
import { availableVariables } from '../src/studio/scenarios/cel/variables.ts'
import {
  attach,
  detach,
  moveAttachment,
  attachmentSources,
  attachmentProblem,
  serviceFile,
} from '../src/studio/scenarios/attachments/model.ts'

const id = '00000000-0000-4000-9000-000000000011'
const file = {
  id,
  serviceId: 's',
  name: 'invoice.pdf',
  mimeType: 'application/pdf',
  kind: 'document',
  size: 8000,
  created: new Date(),
}
const block = (id, type, metadata) => ({ id, type, metadata: JSON.stringify(metadata) })
const entry = (next) => block('start', 'command', { scope: 'entry', command: '/start', next })
const ok = block('ok', 'send_message', { text: 'Your document' })
const failed = block('failed', 'send_message', { text: 'Error' })
const download = block('download', 'http', {
  method: 'GET',
  url: 'https://example.test/report',
  response: { type: 'file' },
  on: { success: 'ok', error: 'failed' },
})
const blocks = [entry('download'), download, ok, failed]
const sources = (graph, current = 'ok') =>
  attachmentSources(graph, availableVariables(graph, current, 'en'), 'en')
const [report] = sources(blocks)
const ask = block('ask.file', 'wait_message', { next: 'ok' })
const replies = sources([entry('ask.file'), ask, ok])
const all = replies.find((s) => s.list)
const first = replies.find((s) => !s.list)

test('Only typed outputs from earlier successful API requests are offered as files', () => {
  assert.deepEqual(
    sources(blocks).map((s) => s.ref),
    ['download.result.body.id'],
  )
  assert.deepEqual(sources(blocks, 'failed'), [])
  assert.deepEqual(sources(blocks, 'download'), [])
  const request = { method: 'GET', url: 'https://example.test/result', response: { type: 'json' } }
  const poll = () =>
    block('poll', 'poll_http', {
      request,
      success_when: 'response.body.done',
      on: { success: 'ok', error: 'failed', timeout: 'failed' },
    })
  assert.deepEqual(sources([entry('poll'), poll(), ok, failed]), [])
  request.response.files = [{ source: 'response.body.pdf' }]
  const graph = [entry('poll'), poll(), ok, failed]
  const [batch] = sources(graph)
  assert.equal(batch.list, true)
  assert.deepEqual(attach({}, batch), { fileIds: { ref: 'poll.result.fileIds' } })
  assert.deepEqual(sources(graph, 'failed'), [])
})

test('Single files can be mixed, reordered and removed without changing caption or buttons', () => {
  const original = Object.freeze({
    text: 'Report',
    buttons: [{ text: 'Next', command: '/next' }],
    next: 'next',
  })
  const updated = attach(attach(attach(original, id), report), first)
  assert.deepEqual(updated.fileIds, [
    id,
    { ref: 'download.result.body.id' },
    { ref: 'ask.file.result.files.0.id' },
  ])
  assert.equal(attachmentProblem(updated, 'en'), '')
  assert.equal(attach(updated, id), updated)
  assert.equal(attach(updated, report), updated)
  const moved = moveAttachment(updated, 0, 1)
  assert.deepEqual(moved.fileIds, [
    { ref: 'download.result.body.id' },
    id,
    { ref: 'ask.file.result.files.0.id' },
  ])
  assert.deepEqual(detach(detach(detach(moved, 1), 1), 0), original)
  assert.equal(updated.fileIds[0], id)
})

test('Whole lists are single references and never silently replace individual files', () => {
  const batch = attach({ text: 'Caption' }, all)
  assert.deepEqual(batch, { text: 'Caption', fileIds: { ref: 'ask.file.result.fileIds' } })
  assert.equal(attachmentProblem(batch, 'ru'), '')
  assert.equal(attach(batch, report), batch)
  assert.equal(attach(batch, id), batch)
  const one = attach({}, id)
  assert.equal(attach(one, all), one)
  assert.deepEqual(detach(batch, 0), { text: 'Caption' })
})

test('Service file metadata is scoped to a service, never another service or a customer dialog', () => {
  assert.ok(serviceFile(file, 's'))
  assert.ok(!serviceFile({ ...file, dialogId: 'd' }, 's'))
  assert.ok(!serviceFile(file, 'other'))
  assert.ok(!serviceFile({ ...file, id: 'bad' }, 's'))
})

test('Existing media and custom references survive, invalid shapes cannot be submitted', () => {
  const media = { ref: 'download.result.body' }
  assert.equal(attachmentProblem({ media }, 'ru'), '')
  assert.equal(attachmentProblem({ fileIds: [{ ref: 'dialog.document' }] }, 'en'), '')
  assert.equal(attachmentProblem({ fileIds: { ref: 'state.documents' } }, 'en'), '')
  assert.deepEqual(attach({ media }, id), { media })
  for (const value of [
    { media, text: 'No' },
    { media, fileIds: [id] },
    { media: 'raw' },
    { fileIds: id },
    { fileIds: [] },
    { fileIds: ['not-an-id'] },
    { fileIds: ['00000000-0000-0000-0000-000000000000'] },
    { fileIds: [{ ref: '{{ input.id }}' }] },
    { fileIds: [{ ref: 'state.file', extra: true }] },
    { fileIds: null },
  ])
    assert.ok(attachmentProblem(value, 'en'), JSON.stringify(value))
})

test('Question, choice and checkout keep files on their message through editing and removal', () => {
  const choice = emptyLargeBlock('choice', 'order', 'ok')
  const drafts = [
    { ...emptyLargeBlock('question', 'order', 'ok'), text: 'Comment?', variable: 'input.note' },
    {
      ...choice,
      text: 'Delivery?',
      variable: 'input.delivery',
      options: choice.options.map((option, i) => ({ ...option, text: i ? 'Delivery' : 'Pickup' })),
    },
    {
      ...emptyLargeBlock('checkout', 'order', 'ok'),
      text: 'Order',
      amount: '19.90',
      button: 'Pay',
      canceled: 'failed',
    },
  ]
  for (const draft of drafts) {
    const withFile = attach(draft, id)
    const graph = [entry('order'), ...buildLargeBlock(withFile).replacement, ok, failed]
    const reopened = largeBlocks(graph).get(draft.id)?.draft
    assert.deepEqual(reopened?.fileIds, [id], draft.kind)
    const sendId = draft.messageId ?? draft.id
    const saved = buildLargeBlock({ ...reopened, text: 'Edited' }).replacement
    const original = JSON.parse(saved.find((item) => item.id === sendId).metadata)
    assert.deepEqual(original.fileIds, [id])
    const without = buildLargeBlock(detach({ ...reopened, text: 'Edited' }, 0)).replacement
    const updated = JSON.parse(without.find((item) => item.id === sendId).metadata)
    delete original.fileIds
    assert.deepEqual(updated, original)
  }
})

test('Studio shows real file names and block outputs in both locales, hiding dialog files', async (t) => {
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
  const { Attachments } = await vite.ssrLoadModule('/src/studio/scenarios/attachments/index.tsx')
  const { ServiceFiles } = await vite.ssrLoadModule(
    '/src/studio/scenarios/attachments/ServiceFiles.tsx',
  )
  const props = { serviceId: 's', blocks, blockId: 'ok', onChange: () => {} }
  client.setQueryData(['studio', 'service-file', 's', id], file)
  const privateFile = {
    ...file,
    id: id.slice(0, -1) + '2',
    name: 'customer-secret.txt',
    dialogId: 'd',
  }
  client.setQueryData(['studio', 'service-files', 's'], {
    pages: [{ items: [privateFile, file], size: 20, total: 2, page: 0 }],
    pageParams: [0],
  })
  const render = (element) =>
    renderToStaticMarkup(h(QueryClientProvider, { client }, h(LocaleProvider, {}, element)))
  for (const locale of ['ru', 'en']) {
    const ru = locale === 'ru'
    Object.defineProperty(globalThis, 'localStorage', {
      value: { getItem: () => locale },
      configurable: true,
    })
    const selected = render(h(Attachments, { ...props, value: attach(attach({}, id), report) }))
    assert.match(selected, /invoice\.pdf/)
    assert.match(selected, ru ? /Файл из ответа/ : /Response file/)
    assert.doesNotMatch(selected, /steps\.download|download\.result|00000000-/)
    assert.match(selected, ru ? /Добавить ещё файл/ : /Add another file/)
    const preview = render(
      h(Attachments, { ...props, value: attach(attach({}, id), report), onChange: undefined }),
    )
    assert.match(preview, /invoice\.pdf/)
    assert.doesNotMatch(preview, /<button|Удалить|Remove|Add another file/)
    const legacy = render(
      h(Attachments, { ...props, value: { media: { ref: 'download.result.body' } } }),
    )
    assert.match(legacy, ru ? /Добавить подпись/ : /Add a caption/)
    const list = render(h(ServiceFiles, { ...props, selected: [], busy: false }))
    assert.match(list, /invoice\.pdf/)
    assert.doesNotMatch(list, /customer-secret/)
    assert.match(list, ru ? /Загрузить в файлы сервиса/ : /Upload to service files/)
  }
})

test('The output type on a real download remains visible at the point of attachment', () => {
  const metadata = JSON.parse(download.metadata)
  metadata.response.kind = 'video'
  const graph = [entry('download'), block('download', 'http', metadata), ok, failed]
  assert.equal(sources(graph)[0].label, 'Response video')
})
