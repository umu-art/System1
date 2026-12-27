import test from 'node:test'
import assert from 'node:assert/strict'
import path from 'node:path'
import { createElement as h } from 'react'
import { DropdownMenu } from 'radix-ui'
import { renderToStaticMarkup } from 'react-dom/server'
import { createServer } from 'vite'
import { moveTab, tabOffset, tabPlacement } from '../src/studio/scenarios/tabOrder.ts'
import { studioPath } from '../src/studio/routes.ts'

function strip(widths) {
  let left = 0
  return widths.map((offsetWidth) => {
    const offsetLeft = left
    left += offsetWidth + 3
    return { offsetLeft, offsetWidth }
  })
}

test('Moving one tab keeps every other tab in order and is reversible', () => {
  const ids = Object.freeze(['support', 'video', 'start', 'help'])
  const moved = moveTab(ids, 1, 3)
  assert.deepEqual(moved, ['support', 'start', 'help', 'video'])
  assert.deepEqual(moveTab(moved, 3, 1), ids)
  assert.equal(moveTab(ids, 3, 4), ids)
  assert.equal(moveTab(ids, 0, -1), ids)
  assert.equal(moveTab(ids, 2, 2), ids)
})

test('The dragged edge crosses the midpoint of the neighbouring tab regardless of its width', () => {
  const slots = strip([148, 230, 112])
  assert.equal(tabPlacement(slots, 1, 58).to, 1)
  assert.equal(tabPlacement(slots, 1, 59).to, 2)
  assert.equal(tabPlacement(slots, 1, -76).to, 1)
  assert.equal(tabPlacement(slots, 1, -77).to, 0)
  assert.equal(tabPlacement(slots, 0, 4).to, 0)
  assert.equal(tabPlacement(slots, 2, 10).dx, 0)
  assert.equal(tabPlacement(slots, 0, -10).dx, 0)
})

test('A drag preview reserves the same space as the final order, including scrolled-off tabs', () => {
  const widths = [112, 172, 235, 123, 219, 148]
  const slots = strip(widths)
  const ids = widths.map((_, i) => String(i))
  for (let from = 0; from < ids.length; from++) {
    for (let to = 0; to < ids.length; to++) {
      const order = moveTab(ids, from, to)
      const after = strip(order.map((id) => widths[Number(id)]))
      const delta = after[to].offsetLeft - slots[from].offsetLeft
      const pos = tabPlacement(slots, from, delta)
      assert.equal(pos.to, to)
      slots.forEach((slot, i) =>
        assert.equal(slot.offsetLeft + tabOffset(i, pos), after[order.indexOf(ids[i])].offsetLeft),
      )
    }
  }
  assert.equal(tabPlacement(slots, 0, 12000).to, 5)
  assert.equal(tabPlacement(slots, 5, -12000).to, 0)
})

test('Reordering preserves the active workflow, its link, close action and create menu in RU and EN', async (t) => {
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
  t.after(async () => {
    if (previous) Object.defineProperty(globalThis, 'localStorage', previous)
    else delete globalThis.localStorage
    await vite.close()
  })
  const { ScenarioTabs, ScenarioTabMenu } = await vite.ssrLoadModule(
    '/src/studio/scenarios/ScenarioTabs.tsx',
  )
  const { LocaleProvider } = await vite.ssrLoadModule('/src/studio/locale.tsx')
  const serviceId = crypto.randomUUID()
  const rows = ['/start', '/video', '/support'].map((title) => ({
    id: crypto.randomUUID(),
    title,
    subtitle: '',
    trigger: '',
    pending: false,
  }))
  const current = rows[1].id
  const order = moveTab(
    rows.map((r) => r.id),
    1,
    2,
  )
  const props = {
    serviceId,
    rows,
    tabs: order.map((id) => rows.find((r) => r.id === id)),
    current,
    create: () => {},
  }
  const href = studioPath(serviceId, { section: 'scenarios', workflowId: current })
  for (const locale of ['ru', 'en']) {
    Object.defineProperty(globalThis, 'localStorage', {
      configurable: true,
      value: { getItem: () => locale },
    })
    const page = renderToStaticMarkup(h(LocaleProvider, {}, h(ScenarioTabs, props)))
    const renderMenu = (options) =>
      renderToStaticMarkup(
        h(
          LocaleProvider,
          {},
          h(DropdownMenu.Root, { defaultOpen: true, modal: false }, h(ScenarioTabMenu, options)),
        ),
      )
    const longList = Array.from({ length: 60 }, (_, index) => ({
      ...rows[0],
      id: String(index),
      title: 'Workflow ' + index,
    }))
    const menu = renderMenu({ ...props, rows: longList })
    const label = locale === 'ru' ? 'Создать сценарий' : 'Create workflow'
    assert.equal(menu.match(/role="menuitem"/g)?.length, longList.length + 1)
    assert.ok(menu.indexOf('Workflow 59') > 0)
    assert.ok(menu.indexOf('role="separator"') > menu.indexOf('Workflow 59'))
    assert.ok(menu.indexOf('>' + label + '<') > menu.indexOf('role="separator"'))
    const empty = renderMenu({ ...props, rows: [], create: undefined })
    assert.doesNotMatch(empty, /role="separator"/)
    assert.match(empty, /role="menuitem"[^>]*aria-disabled="true"/)
    const links = page.match(/<a [^>]*>/g)
    assert.equal(links.length, 3)
    assert.ok(links[2].includes('aria-current="page"'))
    assert.ok(links[2].includes('href="' + href + '"'))
    assert.ok(links.every((link) => link.includes('Alt+Shift+ArrowLeft Alt+Shift+ArrowRight')))
    assert.ok(page.includes(locale === 'ru' ? 'Закрыть вкладку «/video»' : 'Close tab “/video”'))
    assert.ok(
      page.includes(locale === 'ru' ? 'Создать или открыть сценарий' : 'Create or open a workflow'),
    )
  }
})
