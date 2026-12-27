import test from 'node:test'
import assert from 'node:assert/strict'
import path from 'node:path'
import { createElement as h } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { createServer } from 'vite'
import { edit, createBlock } from '../src/studio/scenarios/lifecycle.ts'
import { emptyLargeBlock, buildLargeBlock, newRule } from '../src/studio/scenarios/blocks/model.ts'

test('A server conflict shows the changed question once, without hidden internals in RU and EN', async (t) => {
  const root = path.resolve(import.meta.dirname, '..')
  const vite = await createServer({
    root,
    configFile: false,
    appType: 'custom',
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    resolve: { alias: { '@': path.join(root, 'src') } },
    optimizeDeps: { noDiscovery: true, include: [] },
  })
  const previous = Object.getOwnPropertyDescriptor(globalThis, 'localStorage')
  const client = new QueryClient()
  t.after(async () => {
    client.clear()
    await vite.close()
    if (previous) Object.defineProperty(globalThis, 'localStorage', previous)
    else delete globalThis.localStorage
  })
  const { Resolve } = await vite.ssrLoadModule('/src/studio/scenarios/Resolve.tsx')
  const { LocaleProvider } = await vite.ssrLoadModule('/src/studio/locale.tsx')
  const question = {
    ...emptyLargeBlock('question', 'ask'),
    text: 'Which city?',
    variable: 'input.city',
    rules: [{ ...newRule('ask'), type: 'max', argument: '80', message: 'RETRY_HINT' }],
  }
  const blocks = (q) => [
    createBlock('command', 'start', { scope: 'entry', command: '/book', next: 'ask' }),
    ...buildLargeBlock(q).replacement,
  ]
  const live = blocks(question)
  const proposed = blocks({ ...question, text: 'Where would you like to stay?' })
  for (const locale of ['en', 'ru']) {
    Object.defineProperty(globalThis, 'localStorage', {
      configurable: true,
      value: { getItem: () => locale },
    })
    const render = (version) =>
      renderToStaticMarkup(
        h(
          QueryClientProvider,
          { client },
          h(
            LocaleProvider,
            {},
            h(Resolve, {
              draft: edit(undefined, live, live),
              live: version,
              missing: [],
              serviceId: 's',
              onResolve: () => assert.fail('No automatic merge'),
            }),
          ),
        ),
      )
    const result = render(proposed)
    const closed = render(blocks({ ...question, variable: '', next: '' }))
    assert.match(
      closed,
      locale === 'ru' ? /После ответа.*Завершить сценарий/ : /After a valid reply.*End workflow/,
    )
    assert.doesNotMatch(closed, /studioEnd|ask__end|Изменить переменные|Edit variables/)
    assert.match(result, locale === 'ru' ? /в опубликованной версии/ : /published version/)
    assert.match(result, /Which city\?/)
    assert.match(result, /Where would you like to stay\?/)
    assert.match(result, locale === 'ru' ? /Обновить черновик/ : /Update draft/)
    assert.doesNotMatch(result, /RETRY_HINT|ask__|input.city|CEL|Copilot|Тестировать/)
  }
})
