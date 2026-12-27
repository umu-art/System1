import test from 'node:test'
import assert from 'node:assert/strict'
import path from 'node:path'
import { createElement as h } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { createServer } from 'vite'
import { frame, cycle } from '../src/studio/scenarios/zephyr/motion.ts'
import { animate } from '../src/studio/scenarios/zephyr/animation.ts'

test('Zephyr keeps the original gaze, nod, checkmark and blink, plus a rare blush', () => {
  const still = frame('idle', 0)
  assert.equal(still.eyes, 'M9.3 9.6l0 2.8M14.7 9.6l0 2.8')
  assert.equal(still.blush, 0)
  assert.notEqual(frame('idle', 0.865 * cycle).eyes, still.eyes)
  assert.match(frame('review', 0.22 * cycle).transform, /scale\(1.07 0.9\)/)
  assert.match(frame('asking', 1).transform, /rotate\(16\)/)
  assert.ok(frame('success', 1).tick)
  assert.match(frame('error', 1).eyes, /L/)
  assert.equal(frame('shy', 1).blush, 1)
  assert.deepEqual(frame('shy', cycle), still)
  for (const mood of [
    'idle',
    'reading',
    'thinking',
    'writing',
    'asking',
    'review',
    'success',
    'error',
    'shy',
  ]) {
    for (let n = 0; n <= 120; n++)
      assert.doesNotMatch(JSON.stringify(frame(mood, (n * cycle) / 120)), /NaN|Infinity|null/)
  }
})

function globalValue(t, name, value) {
  const previous = Object.getOwnPropertyDescriptor(globalThis, name)
  Object.defineProperty(globalThis, name, { value, configurable: true })
  t.after(() => {
    if (previous) Object.defineProperty(globalThis, name, previous)
    else delete globalThis[name]
  })
}

test('The mascot has no pending frames offscreen, in a hidden tab, with reduced motion or after unmount', (t) => {
  const document = Object.assign(new EventTarget(), { hidden: false })
  const media = Object.assign(new EventTarget(), { matches: false })
  const pending = new Map()
  let id = 0
  let observe
  globalValue(t, 'document', document)
  globalValue(t, 'window', { matchMedia: () => media })
  globalValue(
    t,
    'IntersectionObserver',
    class {
      constructor(callback) {
        observe = (visible) => callback([{ isIntersecting: visible }])
      }
      observe() {}
      disconnect() {}
    },
  )
  globalValue(t, 'requestAnimationFrame', (fn) => {
    pending.set(++id, fn)
    return id
  })
  globalValue(t, 'cancelAnimationFrame', (handle) => pending.delete(handle))
  t.mock.method(Math, 'random', () => 0)
  const painted = []
  const show = (mood) => painted.push(mood)
  const stop = animate({}, 'idle', show)
  assert.equal(pending.size, 0)
  observe(true)
  const tick = (seconds) => {
    assert.equal(pending.size, 1)
    const fn = pending.get(id)
    pending.delete(id)
    fn(performance.now() + seconds * 1000)
  }
  tick(1)
  tick(3 * cycle + 1)
  tick(4 * cycle + 1)
  assert.deepEqual(painted, ['idle', 'idle', 'shy', 'idle'])
  observe(false)
  assert.equal(pending.size, 0)
  observe(true)
  document.hidden = true
  document.dispatchEvent(new Event('visibilitychange'))
  assert.equal(pending.size, 0)
  document.hidden = false
  document.dispatchEvent(new Event('visibilitychange'))
  assert.equal(pending.size, 1)
  media.matches = true
  media.dispatchEvent(new Event('change'))
  assert.equal(pending.size, 0)
  media.matches = false
  media.dispatchEvent(new Event('change'))
  assert.equal(pending.size, 1)
  stop()
  observe(true)
  assert.equal(pending.size, 0)
  const finish = animate({}, 'review', show)
  observe(true)
  tick(1)
  tick(cycle)
  assert.equal(pending.size, 0)
  assert.equal(painted.at(-1), 'idle')
  finish()
})

test('Both buttons start with a silent inline mascot, no chat controls or requests in RU/EN', async (t) => {
  const root = path.resolve(import.meta.dirname, '..')
  const vite = await createServer({
    root,
    configFile: false,
    appType: 'custom',
    server: { middlewareMode: true, hmr: false, watch: null, ws: false },
    resolve: { alias: { '@': path.join(root, 'src') } },
    optimizeDeps: { noDiscovery: true, include: [] },
  })
  t.after(() => vite.close())
  const { LocaleProvider } = await vite.ssrLoadModule('/src/studio/locale.tsx')
  const { CopilotButton } = await vite.ssrLoadModule('/src/studio/scenarios/CopilotButton.tsx')
  let language
  globalValue(t, 'localStorage', { getItem: () => language })
  const fetch = t.mock.method(globalThis, 'fetch', () => assert.fail('Unexpected fetch'))
  for (language of ['ru', 'en']) {
    for (const compact of [true, false]) {
      const page = renderToStaticMarkup(h(LocaleProvider, {}, h(CopilotButton, { compact })))
      assert.ok(
        page.includes(language === 'ru' ? 'Поздороваться с Зефиром' : 'Say hello to Zephyr'),
      )
      assert.match(page, /<svg[^>]*viewBox="0 0 24 24"/)
      assert.match(page, /role="status"[^>]*><\/span>/)
      assert.doesNotMatch(page, /aria-controls|aria-expanded|<dialog|<textarea|<form/)
    }
  }
  assert.equal(fetch.mock.callCount(), 0)
})
