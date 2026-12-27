import test from 'node:test'
import assert from 'node:assert/strict'
import path from 'node:path'
import { createElement as h, Fragment } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { createServer } from 'vite'

test('Studio picker keeps native option labels, empty values and rich destinations', async (t) => {
  const root = path.resolve(import.meta.dirname, '..')
  const vite = await createServer({
    root,
    configFile: false,
    appType: 'custom',
    server: { middlewareMode: true, hmr: false, ws: false, watch: null },
    resolve: { alias: { '@': path.join(root, 'src') } },
    optimizeDeps: { noDiscovery: true, include: [] },
  })
  t.after(() => vite.close())
  const { Select } = await vite.ssrLoadModule('/src/studio/Select.tsx')
  const render = (props, ...children) => renderToStaticMarkup(h(Select, props, ...children))
  const choices = [
    h('option', { value: '' }, 'Завершить'),
    h(
      Fragment,
      {},
      h(
        'optgroup',
        { label: 'Дальше' },
        h('option', { value: 'ask' }, 'Вопрос', ' · ', 'Город'),
        h('option', { value: 'issue', disabled: true }, 'Удалённый блок'),
      ),
    ),
  ]

  const blank = render({ value: '', 'aria-label': 'После ответа' }, ...choices)
  assert.match(blank, /<button[^>]+type="button"[^>]+role="combobox"/)
  assert.match(blank, /aria-label="После ответа"/)
  assert.match(blank, /Завершить/)
  assert.doesNotMatch(blank, /Удалённый блок|Город/)
  // The form control Radix supplies must never act as the visible picker.
  assert.doesNotMatch(blank, /<select(?![^>]*aria-hidden="true")/)

  const option = (id, label) => h('span', { 'data-id': id }, label)
  const city = render({ value: 'ask', renderOption: option, id: 'next' }, ...choices)
  assert.match(city, /id="next"/)
  assert.match(city, /data-id="ask">Вопрос · Город/)
  assert.match(
    render({ value: 'ask', renderOption: option, renderValue: () => 'Город' }, ...choices),
    />Город</,
  )
  assert.match(render({ value: 'issue' }, ...choices), /Удалённый блок/)
  assert.match(render({ value: 'POST' }, h('option', {}, 'GET'), h('option', {}, 'POST')), />POST</)
  assert.match(render({ value: 0 }, h('option', { value: 0 }, 'Ноль')), />Ноль</)
  assert.match(
    render({ value: 'en' }, h('option', { lang: 'en', value: 'en' }, 'English')),
    /lang="en">English</,
  )
  assert.match(
    render({ value: '', required: true, disabled: true }, ...choices),
    /<button[^>]+aria-required="true"[^>]+disabled=""/,
  )
  assert.match(
    render({ value: '', placeholder: 'Нет вариантов' }),
    /<button[^>]+disabled=""[^>]*>.*Нет вариантов/,
  )
})
