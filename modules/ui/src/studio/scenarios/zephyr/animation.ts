import { cycle, type Mood } from './motion.ts'

// Keep the small idle blink. A bashful glance occasionally replaces one
// full idle cycle and never interrupts a response to the user.
function idleSequence() {
  const next = () => 13 + Math.floor(Math.random() * 12)
  let shy = 3 + Math.floor(Math.random() * 4)
  return (seconds: number): Mood => {
    const index = Math.floor(seconds / cycle)
    if (index > shy) shy = index + next()
    return index === shy ? 'shy' : 'idle'
  }
}

export function animate(
  element: SVGSVGElement,
  mood: Mood,
  paint: (mood: Mood, seconds: number) => void,
) {
  const reduced = window.matchMedia('(prefers-reduced-motion: reduce)')
  const idle = idleSequence()
  let disposed = false
  let visible = false
  let request: number | undefined
  let start = 0
  let last = 0

  function stop() {
    if (request !== undefined) cancelAnimationFrame(request)
    request = undefined
  }

  function update(now: number) {
    const seconds = Math.max(0, now - start) / 1000
    if (mood !== 'idle' && seconds >= cycle) {
      paint('idle', 0)
      return
    }
    if (now - last >= 1000 / 30 - 1) {
      paint(mood === 'idle' ? idle(seconds) : mood, seconds)
      last = now
    }
    request = requestAnimationFrame(update)
  }

  function sync() {
    stop()
    if (disposed || !visible || document.hidden) return
    if (reduced.matches) {
      paint(mood, mood === 'idle' ? 0 : 1)
      return
    }
    start = last = performance.now()
    paint(mood, 0)
    request = requestAnimationFrame(update)
  }

  // The inspector and the canvas use different buttons at narrow widths.
  const observer = new IntersectionObserver((entries) => {
    visible = entries.at(-1)?.isIntersecting ?? false
    sync()
  })
  observer.observe(element)
  document.addEventListener('visibilitychange', sync)
  reduced.addEventListener('change', sync)
  return () => {
    disposed = true
    stop()
    observer.disconnect()
    document.removeEventListener('visibilitychange', sync)
    reduced.removeEventListener('change', sync)
  }
}
