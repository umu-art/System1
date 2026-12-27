export type Camera = { x: number; y: number; z: number }

export function scale(cam: Camera, factor: number, x: number, y: number) {
  const z = Math.min(2, Math.max(Math.min(0.045, cam.z), cam.z * factor))
  return { z, x: x - ((x - cam.x) * z) / cam.z, y: y - ((y - cam.y) * z) / cam.z }
}

// Keep input synchronous for pinch, hit testing and selection. Draw only the last
// pose of a frame, independent of the number of wheel events or graph nodes.
export function createCamera(
  paint: (next: Camera, previous?: Camera) => void,
  schedule: typeof requestAnimationFrame = requestAnimationFrame,
  cancel: typeof cancelAnimationFrame = cancelAnimationFrame,
) {
  let current = { x: 0, y: 0, z: 1 }
  let shown: Camera | undefined
  let frame: number | undefined
  function draw() {
    frame = undefined
    if (shown === current) return
    paint(current, shown)
    shown = current
  }
  function stop() {
    if (frame !== undefined) cancel(frame)
    frame = undefined
  }
  return {
    get: () => current,
    set(next: Camera | ((c: Camera) => Camera)) {
      current = typeof next === 'function' ? next(current) : next
      if (frame === undefined && shown !== current) frame = schedule(draw)
    },
    flush() {
      stop()
      draw()
    },
    stop,
  }
}

export function gridOffset({ x, y, z }: Camera) {
  const pitch = 18 * z * 2 ** Math.max(0, Math.ceil(Math.log2(0.6 / z)))
  // The grid extends 40px past each edge. Centre the first dot on the
  // canvas origin, including when the user drags through negative space.
  const offset = (v: number) => ((((v + 40) % pitch) + pitch) % pitch) - pitch / 2
  return {
    pitch,
    x: offset(x),
    y: offset(y),
    radius: Math.max(0.82, Math.min(1.35, z)),
  }
}
