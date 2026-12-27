import test from 'node:test'
import assert from 'node:assert/strict'
import { createCamera, gridOffset, scale } from '../src/studio/scenarios/camera.ts'

function setup() {
  const paints = []
  const scheduled = new Map()
  let id = 0
  const camera = createCamera(
    (pose) => paints.push(pose),
    (callback) => {
      scheduled.set(id, callback)
      return id++
    },
    (key) => scheduled.delete(key),
  )
  function tick() {
    const queue = [...scheduled.values()]
    scheduled.clear()
    for (const draw of queue) draw()
  }
  return { camera, paints, scheduled, tick }
}

test('Trackpad bursts draw once per frame, selection uses every delta before the paint', () => {
  const { camera, paints, scheduled, tick } = setup()
  for (let f = 1; f <= 30; f++) {
    for (let i = 0; i < 8; i++) camera.set((c) => ({ ...c, x: c.x - 1.5, y: c.y + 4 }))
    assert.deepEqual(camera.get(), { x: -12 * f, y: 32 * f, z: 1 })
    assert.equal(scheduled.size, 1)
    tick()
    assert.equal(paints.length, f)
    assert.deepEqual(paints.at(-1), camera.get())
  }
})
test('Zoom stays anchored at the cursor and a pending frame is cancelled on exit', () => {
  const { camera, paints, tick, scheduled } = setup()
  camera.set({ x: 10, y: 20, z: 1 })
  camera.set((c) => scale(c, 1.5, 90, 100))
  assert.deepEqual(camera.get(), { x: -30, y: -20, z: 1.5 })
  camera.flush()
  assert.equal(scheduled.size, 0)
  camera.set({ x: 0, y: 0, z: 1 })
  camera.stop()
  tick()
  assert.equal(paints.length, 1)
})
test('The repeating grid stays aligned with graph coordinates at both zoom extremes', () => {
  for (const z of [0.01, 0.045, 0.59, 0.6, 0.92, 1, 1.87, 2]) {
    for (const x of [-180.5, -1, 0, 184.62, 7777]) {
      const dot = gridOffset({ x, y: -x, z })
      assert.ok(dot.pitch >= 10.8 - 1e-6 && dot.pitch <= 36)
      for (const [pan, offset] of [
        [x, dot.x],
        [-x, dot.y],
      ]) {
        assert.ok(Math.abs(offset) <= dot.pitch / 2)
        const steps = (pan + 40 - offset - dot.pitch / 2) / dot.pitch
        assert.ok(Math.abs(steps - Math.round(steps)) < 1e-8)
      }
    }
  }
})
