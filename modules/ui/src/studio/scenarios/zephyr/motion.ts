// The 24 × 24 paths and timings come from artifacts/copilot-mascot/zephyr.js.
// A frame contains only SVG attributes. Rendering it needs no DOM or timers.
export const cycle = 3.6
export type Mood =
  | 'idle'
  | 'reading'
  | 'thinking'
  | 'writing'
  | 'asking'
  | 'review'
  | 'success'
  | 'error'
  | 'shy'

const wave = (x: number) => Math.sin(x * 2 * Math.PI)
const clamp = (x: number) => Math.min(1, Math.max(0, x))
const ease = (x: number) => clamp(x) ** 2 * (3 - 2 * clamp(x))

export function frame(mood: Mood, seconds: number) {
  const reaction = mood === 'success' || mood === 'error'
  const elapsed = reaction ? Math.min(seconds, 3.59) : seconds
  const p = (elapsed / cycle) % 1
  const bump = (start: number, duration: number) =>
    Math.sin(Math.PI * clamp((p - start) / duration)) ** 2
  const hold = (start: number, end: number, duration: number) =>
    ease((p - start) / duration) - ease((p - end) / duration)

  let x = 0
  let y = -0.28 * wave(p)
  let angle = 0
  let width = 1
  let height = 1
  let dx = 0
  let dy = 0
  let eyes = reaction ? 1 : 1 - 0.97 * bump(0.84, 0.05)
  let tilt = 0
  let skirt = 0.12 * wave(p)
  let stamp = 0
  let squeeze = 0
  let droop = 0
  let blush = 0

  switch (mood) {
    case 'reading':
      dx =
        -1.6 +
        3.2 *
          (ease(p / 0.37) -
            ease((p - 0.37) / 0.08) +
            ease((p - 0.45) / 0.37) -
            ease((p - 0.82) / 0.18))
      dy = 1.1 + 1.1 * hold(0.36, 0.82, 0.09)
      angle = dx * 2
      y = 0.38 * dy
      break
    case 'thinking': {
      const look = hold(0.05, 0.73, 0.17)
      dx = 1.65 * look - 2.9 * hold(0.45, 0.72, 0.12)
      dy = -2 * look
      angle = (-10 * dx) / 1.65
      y -= 0.65 * look
      eyes *= 1 - 0.38 * bump(0.4, 0.12)
      break
    }
    case 'writing':
      dx = 1.35 * wave(p * 2)
      dy = 1.45 + 0.32 * wave(p * 6)
      angle = 4 * wave(p * 2)
      y = 0.4 * wave(p * 6)
      skirt = 0.64 * wave(p * 6 + 0.12)
      break
    case 'asking': {
      const question = hold(0.03, 0.69, 0.16)
      angle = 16 * question - 4 * bump(0.7, 0.23)
      dx = 0.65 * question
      dy = -0.65 * question
      tilt = 0.65 * question
      y -= 0.58 * bump(0.18, 0.29)
      break
    }
    case 'review': {
      const nod = bump(0.08, 0.28) + 0.72 * bump(0.38, 0.26)
      y += 1.3 * nod
      dy = 1.4 * nod
      width += 0.07 * nod
      height -= 0.1 * nod
      eyes *= 1 - 0.87 * nod
      break
    }
    case 'success': {
      const down = bump(0.055, 0.14)
      const lift = bump(0.15, 0.21)
      stamp = hold(0.13, 0.51, 0.14)
      eyes *= 1 - 0.98 * hold(0.052, 0.64, 0.08)
      y += 0.96 * down - 0.75 * lift
      height += 0.05 * lift - 0.086 * down
      width += 0.064 * down
      break
    }
    case 'error': {
      const shake = hold(0.033, 0.3, 0.08) * wave((p - 0.04) * 6.2)
      const sad = hold(0.09, 0.67, 0.17)
      const fall = hold(0.29, 0.64, 0.155)
      squeeze = hold(0.036, 0.395, 0.085)
      droop = 0.67 * fall
      x = 1.86 * shake
      angle = 8 * shake + 4 * fall
      dx = 1.04 * shake
      dy = 1.65 * sad - 0.95 * squeeze
      height -= 0.112 * sad
      width += 0.047 * sad
      y += 1.07 * sad
      eyes *= 1 - 0.6 * sad
      tilt = -0.56 * sad
      break
    }
    case 'shy':
      blush = hold(0.04, 0.68, 0.19)
      angle = -9 * blush
      dx = -0.85 * blush
      dy = 1.3 * blush
      y += 0.85 * blush
      eyes *= 1 - 0.74 * blush
      height -= 0.055 * blush
      break
  }

  const body = `M12 3C5.8 3 3 6.6 3 12.4C3 17 4.7 ${20 + skirt} 6.5 ${20 + skirt}C7.8 ${20 + skirt} 8.1 18.5 9.2 18.5S10.6 ${20.5 - skirt} 12 ${20.5 - skirt}S13.7 18.5 14.8 18.5S16.2 ${20 + skirt} 17.5 ${20 + skirt}C19.3 ${20 + skirt} 21 17 21 12.4C21 6.6 18.2 3 12 3Z`
  function eye(side: number) {
    const cx = 12 + side * 2.7 + dx
    const cy = 11 + dy + side * tilt
    const radius = 1.4 * eyes
    if (squeeze > 0)
      return `M${cx + side * 1.14 * squeeze} ${cy - radius - 1.05 * squeeze}L${cx - side * 0.98 * squeeze} ${cy}L${cx + side * 1.14 * squeeze} ${cy + radius + 1.05 * squeeze}`
    return `M${cx - side * 0.81 * droop} ${cy - radius}l${side * 1.62 * droop} ${2 * radius}`
  }
  const tick =
    stamp > 0
      ? `M8 11l${2.88 * clamp(stamp * 3)} ${2.88 * clamp(stamp * 3)}l${5.12 * clamp((stamp - 0.33333) * 1.5)} ${-5.76 * clamp((stamp - 0.33333) * 1.5)}`
      : undefined
  return {
    transform: `translate(${12 + x} ${12 + y}) rotate(${angle}) scale(${width} ${height}) translate(-12 -12)`,
    body,
    eyes: eye(-1) + eye(1),
    opacity: 1 - clamp(stamp * 6),
    tick,
    blush,
  }
}
