import { useEffect, useRef } from 'react'
import { useTheme } from '@/lib/theme'
import { cn } from '@/lib/utils'

interface System1LogoMotionProps {
  assembled?: boolean
  onAssembled?: () => void
  className?: string
  height?: number
}

// 4 organic drops from modules/ui/public/system1-logo.png (order: top, right, bottom, left)
const DROP_HULLS: [number, number][][] = [
  [
    [0, 15], [3, 10], [9, 4], [12, 2], [14, 1], [18, 0], [33, 0], [37, 1],
    [40, 2], [47, 5], [51, 7], [57, 11], [62, 15], [67, 20], [71, 26],
    [71, 30], [69, 33], [67, 34], [28, 42], [18, 42], [15, 41], [9, 38],
    [4, 34], [0, 26],
  ],
  [
    [0, 21], [2, 15], [4, 11], [11, 4], [13, 3], [19, 1], [23, 0], [25, 0],
    [28, 1], [32, 3], [36, 7], [39, 13], [40, 20], [40, 22], [39, 29],
    [36, 37], [34, 41], [31, 46], [28, 50], [20, 58], [18, 59], [15, 59],
    [13, 58], [12, 57], [8, 49], [4, 39], [2, 33], [0, 26],
  ],
  [
    [0, 15], [2, 13], [5, 11], [7, 10], [16, 6], [26, 2], [29, 1], [33, 0],
    [44, 0], [48, 1], [50, 2], [55, 5], [60, 10], [63, 16], [63, 25],
    [62, 27], [60, 30], [58, 32], [55, 34], [48, 37], [42, 38], [35, 38],
    [28, 37], [19, 34], [9, 29], [4, 25], [0, 21],
  ],
  [
    [0, 35], [1, 27], [3, 21], [7, 13], [10, 9], [18, 1], [20, 0], [24, 0],
    [27, 3], [29, 6], [34, 17], [38, 27], [39, 31], [39, 43], [38, 46],
    [37, 48], [33, 54], [31, 56], [27, 59], [25, 60], [22, 61], [13, 61],
    [9, 59], [5, 55], [2, 50], [1, 46], [0, 40],
  ],
]

const DROP_META = [
  { x0: 42, y0: 8, cx: 73.920619, cy: 29.468556 },
  { x0: 83, y0: 46, cx: 103.004935, cy: 73.187777 },
  { x0: 28, y0: 85, cx: 61.914103, cy: 104.095561 },
  { x0: 8, y0: 32, cx: 27.537295, cy: 64.964575 },
] as const

const RINGS = [0, 3, 2, 1] as const
const LAPS = [1, 3, 4, 2] as const
const PHASES = [0, 0.15015825, -0.95116748, -0.62306343] as const
const TIPS = [10.96, 97.66, -176.67, -84.44].map((deg) => (deg * Math.PI) / 180)
const OMEGAS = LAPS.map((laps) => (-2 * Math.PI * laps) / 16)

const HOME_SCALE = 1.08
const FLIGHT_SIZE = 0.54 * 1.45 // 0.783
const ZOOM = 1.05
const RADIUS = 94
const TILT = 0.333243789
const BASE_AZIMUTH = -2.466439504
const SQRT1_2 = Math.SQRT1_2

const HOME_POS = DROP_META.map((m) => ({
  x: HOME_SCALE * (m.cx - 65.5),
  y: HOME_SCALE * (m.cy - 65.5),
}))

const ARC_CENTERS = HOME_POS.map((h, i) => {
  const nx = -Math.sin(TIPS[i])
  const ny = Math.cos(TIPS[i])
  const dot = h.x * nx + h.y * ny
  return { x: h.x - dot * nx, y: h.y - dot * ny }
})

type Recipe = readonly [
  T: number,
  cut: number,
  arc: number,
  boost: 0 | 1,
  advance: readonly [number, number, number, number],
  delay: readonly [number, number, number, number],
  direct?: number,
]

const OPEN_RECIPE: Recipe = [3.7, 0.82, 0.65, 1, [2.6, 0.65, 1.2, 2.6], [0, 0, 0.1, 0.19]]

const LAND_RECIPES: readonly Recipe[] = [
  [3.7, 0.82, 0.65, 1, [0.85, -1.9, -0.65, 0], [0, 0.19, 0, 0.1]],
  [3.15, 0.6, 0.55, 1, [-1.2, -1.9, -0.65, -1.9], [0.19, 0, 0, 0.19]],
  [3.15, 0.6, 0.55, 1, [-1.2, -1.2, 0, -1.2], [0.19, 0, 0, 0.1]],
  [3.15, 0.78, 0.55, 1, [-1.9, -0.65, 0, 0], [0.1, 0, 0, 0.19]],
  [3.15, 0.78, 1.05, 1, [-0.65, 0.85, 0.85, 0], [0.1, 0, 0.19, 0.1]],
  [2.4, 0.78, 1.05, 1, [-1.2, 0, 0.85, 0.85], [0, 0, 0.19, 0], 1],
  [2.4, 0.78, 0.55, 1, [-1.2, 0, 0.85, -0.65], [0, 0, 0, 0]],
  [3.15, 0.78, 0.55, 1, [-1.2, 0.85, -1.2, -0.65], [0.19, 0.1, 0.19, 0.19]],
  [3.15, 0.78, 0.55, 1, [-1.2, 0.85, 0, 0], [0.19, 0.19, 0.1, 0], 1],
  [3.7, 0.92, 0.65, 1, [-1.2, -2.6, 0, -0.65], [0.19, 0, 0, 0], 1],
  [3.15, 0.78, 0.55, 1, [-1.2, -1.9, 0.85, -0.65], [0.19, 0.19, 0, 0], 1],
  [3.15, 0.78, 0.55, 1, [-1.2, -1.2, 0.85, 0], [0.19, 0.1, 0, 0], 1],
  [3.15, 0.78, 0.55, 0, [-0.5, -0.9, 0.5, 0], [0, 0.1, 0, 0], 1],
  [3.15, 0.78, 0.55, 1, [-0.65, -0.65, 0.85, 0.85], [0, 0, 0, 0], 1],
  [3.15, 0.78, 1.05, 1, [0, 0, 0.85, 0.85], [0, 0, 0.19, 0], 1],
  [2.4, 0.78, 0.55, 1, [-0.65, 0, 0.85, 0.85], [0, 0, 0.1, 0], 1],
  [3.15, 0.78, 1.05, 1, [-0.65, 0, -1.2, 0.85], [0, 0.1, 0.1, 0.19]],
  [3.15, 0.78, 0.55, 1, [-0.65, 0, 0.85, 0.85], [0, 0.19, 0, 0]],
  [3.15, 0.78, 1.05, 0, [-0.5, 0.5, -0.9, -0.5], [0, 0.1, 0.19, 0.19]],
  [3.15, 0.78, 1.05, 1, [-1.2, 0, 0, -0.65], [0, 0, 0.1, 0.19]],
  [3.15, 0.78, 1.05, 1, [-1.2, 0, 0.85, -0.65], [0, 0, 0.1, 0]],
  [3.15, 0.78, 1.05, 0, [0, 0, 0.9, 0], [0, 0, 0, 0], 1],
  [3.15, 0.78, 0.55, 1, [-1.2, 0.85, 0.85, -0.65], [0, 0, 0, 0.19]],
  [3.15, 0.78, 0.55, 1, [-1.2, 0.85, 0, 0], [0, 0, 0, 0.19]],
  [3.15, 0.78, 1.05, 1, [-1.2, -1.2, 0.85, 0], [0.19, 0.1, 0.19, 0]],
  [3.15, 0.78, 1.05, 1, [-1.2, 0, 0.85, 0], [0.19, 0.19, 0, 0]],
  [3.15, 0.78, 1.05, 1, [-1.2, -1.9, -0.65, -0.65], [0.19, 0.19, 0.19, 0.19]],
  [3.15, 0.78, 0.55, 0, [0, 0.9, -0.9, 0.5], [0.1, 0.19, 0, 0], 1],
  [3.15, 0.78, 0.55, 0, [0, -0.5, 0.5, 0], [0, 0.1, 0.1, 0], 1],
  [3.15, 0.78, 0.55, 1, [0, 0, 0.85, -0.65], [0, 0.19, 0, 0], 1],
  [3.15, 0.78, 0.55, 1, [0, 0.85, 0.85, -0.65], [0, 0, 0, 0], 1],
  [3.15, 0.78, 0.55, 0, [0, 0.5, 0.9, 0], [0, 0, 0, 0], 1],
  [3.15, 0.78, 0.55, 0, [0.5, 0, 0.5, 0], [0, 0, 0, 0], 1],
  [3.15, 0.78, 0.55, 1, [0.85, 0, 0, 0.85], [0, 0, 0, 0], 1],
  [3.15, 0.78, 1.05, 1, [0.85, 0, 0.85, 0.85], [0, 0, 0.19, 0], 1],
  [2.4, 0.78, 1.05, 1, [0.85, 0, 0.85, 0.85], [0, 0, 0.19, 0], 1],
  [3.15, 0.78, 0.55, 1, [0, 0.85, -0.65, 0.85], [0, 0, 0, 0.19]],
  [3.15, 0.78, 0.55, 1, [0.85, 0.85, 0.85, 0.85], [0, 0, 0, 0]],
  [3.15, 0.78, 0.55, 1, [0.85, 0, -1.9, -0.65], [0, 0, 0.19, 0.19]],
  [3.15, 0.78, 0.55, 1, [0.85, 0, -1.9, 0], [0, 0, 0.19, 0.1]],
]

function clamp(x: number) {
  return Math.max(0, Math.min(1, x))
}

function smooth(u: number) {
  const c = clamp(u)
  return c * c * c * (10 + c * (-15 + 6 * c))
}

function limit(a: number, m: number) {
  return Math.sign(a) * Math.min(Math.abs(a), m)
}

function projectPoint(ring: number, u: number, v: number, w: number): [number, number, number] {
  const azimuth = (-ring * Math.PI) / 2 + BASE_AZIMUTH
  const ca = Math.cos(azimuth)
  const sa = Math.sin(azimuth)
  const ct = Math.cos(TILT)
  const st = Math.sin(TILT)
  const x = u * ca - v * sa
  const lateral = u * sa + v * ca
  const y = lateral * ct - w * st
  const z = lateral * st + w * ct
  return [RADIUS * x, RADIUS * y, RADIUS * z]
}

function ringPoint(i: number, q: number): [number, number, number] {
  const c = Math.cos(q)
  const s = Math.sin(q)
  return projectPoint(RINGS[i], SQRT1_2 * c, SQRT1_2 + s, SQRT1_2 * c)
}

function flightPose(i: number, t: number) {
  const omega = OMEGAS[i]
  const q = PHASES[i] + omega * t
  const c = Math.cos(q)
  const s = Math.sin(q)
  const [x, y, z] = projectPoint(RINGS[i], SQRT1_2 * c, SQRT1_2 + s, SQRT1_2 * c)
  const [vx, vy] = projectPoint(RINGS[i], -SQRT1_2 * s * omega, c * omega, -SQRT1_2 * s * omega)
  const angle = Math.atan2(vy, vx) + Math.PI - TIPS[i]
  return { x, y, z, angle, size: FLIGHT_SIZE }
}

function transitionPoint(
  i: number,
  recipe: Recipe,
  beat: number,
  direction: 1 | -1,
  s: number,
): { x: number; y: number; z: number } {
  const [T, cut, arcRaw, boost, advance, delay] = recipe
  const arc = direction === 1 ? arcRaw : -arcRaw
  const omega = OMEGAS[i]
  const a = advance[i]

  let B: number
  let F: number
  if (boost === 1) {
    B = a * omega * direction >= 0 ? a : limit(a, 0.45 * cut * Math.abs(omega * T))
    F = smooth(s / cut)
  } else {
    B = limit(a, 0.245 * Math.abs(omega * T))
    const p = s * (1 - s)
    F = 64 * p * p * p
  }

  const q = PHASES[i] + omega * (beat + direction * s * T) + B * F
  const [px, py, pz] = ringPoint(i, q)

  const h = 1 - smooth((s - delay[i]) / (cut - delay[i]))
  const alpha = arc * (1 - smooth((s - 0.18) / 0.82))
  const ca = Math.cos(alpha)
  const sa = Math.sin(alpha)
  const home = HOME_POS[i]
  const center = ARC_CENTERS[i]
  const dx = home.x - center.x
  const dy = home.y - center.y
  const ex = center.x + ca * dx - sa * dy
  const ey = center.y + sa * dx + ca * dy

  return {
    x: h * px + (1 - h) * ex,
    y: h * py + (1 - h) * ey,
    z: h * pz,
  }
}

function transitionPose(i: number, recipe: Recipe, beat: number, direction: 1 | -1, s: number) {
  const pos = transitionPoint(i, recipe, beat, direction, s)
  const size = FLIGHT_SIZE + (HOME_SCALE - FLIGHT_SIZE) * smooth((s - 0.37) / 0.61) ** 1.7

  if (s >= 0.999) {
    return { x: HOME_POS[i].x, y: HOME_POS[i].y, z: 0, angle: 0, size: HOME_SCALE }
  }

  const eps = 0.0015
  const sA = Math.max(0, s - eps)
  const sB = Math.min(1, s + eps)
  const pA = transitionPoint(i, recipe, beat, direction, sA)
  const pB = transitionPoint(i, recipe, beat, direction, sB)
  // For open (direction === -1), s decreases over time so velocity is pA - pB
  const vx = direction === 1 ? pB.x - pA.x : pA.x - pB.x
  const vy = direction === 1 ? pB.y - pA.y : pA.y - pB.y
  const speedSq = vx * vx + vy * vy

  const rawAngle = speedSq > 1e-10 ? Math.atan2(vy, vx) + Math.PI - TIPS[i] : 0
  return { ...pos, angle: rawAngle, size }
}

function drawSmoothClosedHull(ctx: CanvasRenderingContext2D, pts: [number, number][]) {
  const n = pts.length
  if (n < 3) return
  ctx.beginPath()
  const firstMidX = (pts[n - 1][0] + pts[0][0]) / 2
  const firstMidY = (pts[n - 1][1] + pts[0][1]) / 2
  ctx.moveTo(firstMidX, firstMidY)
  for (let i = 0; i < n; i++) {
    const curr = pts[i]
    const next = pts[(i + 1) % n]
    const midX = (curr[0] + next[0]) / 2
    const midY = (curr[1] + next[1]) / 2
    ctx.quadraticCurveTo(curr[0], curr[1], midX, midY)
  }
  ctx.closePath()
}

const SPRITE_SCALE = 4
const SPRITE_PAD = 8

interface DropSprite {
  canvas: HTMLCanvasElement
  pad: number
  scale: number
}

function buildDropSprites(fill: string): DropSprite[] {
  return DROP_HULLS.map((pts) => {
    let maxX = 0
    let maxY = 0
    for (const [x, y] of pts) {
      if (x > maxX) maxX = x
      if (y > maxY) maxY = y
    }
    const w = Math.ceil(maxX + SPRITE_PAD * 2)
    const h = Math.ceil(maxY + SPRITE_PAD * 2)
    const off = document.createElement('canvas')
    off.width = w * SPRITE_SCALE
    off.height = h * SPRITE_SCALE
    const octx = off.getContext('2d')
    if (octx) {
      octx.scale(SPRITE_SCALE, SPRITE_SCALE)
      octx.translate(SPRITE_PAD, SPRITE_PAD)
      octx.fillStyle = fill
      drawSmoothClosedHull(octx, pts)
      octx.fill()
    }
    return { canvas: off, pad: SPRITE_PAD, scale: SPRITE_SCALE }
  })
}

type Stage = 'flight' | 'waiting' | 'landing' | 'home' | 'opening'

export function System1LogoMotion({
  assembled = false,
  onAssembled,
  className,
  height = 112,
}: System1LogoMotionProps) {
  const canvasRef = useRef<HTMLCanvasElement>(null)
  const { theme } = useTheme()
  const assembledRef = useRef(assembled)
  const onAssembledRef = useRef(onAssembled)
  const themeRef = useRef(theme)

  const stateRef = useRef<{
    stage: Stage
    t: number
    beat: number
    recipe: Recipe
    elapsed: number
    notified: boolean
  }>({
    stage: assembled ? 'home' : 'flight',
    t: 14.95,
    beat: 0,
    recipe: LAND_RECIPES[0],
    elapsed: 0,
    notified: false,
  })

  useEffect(() => {
    onAssembledRef.current = onAssembled
  }, [onAssembled])

  useEffect(() => {
    themeRef.current = theme
  }, [theme])

  useEffect(() => {
    assembledRef.current = assembled
    const st = stateRef.current
    if (assembled) {
      if (st.stage === 'home') {
        if (!st.notified) {
          st.notified = true
          onAssembledRef.current?.()
        }
      } else if (st.stage === 'flight' || st.stage === 'opening') {
        if (st.stage === 'opening') {
          st.t = 0
        }
        const beat = 0.4 * Math.ceil(st.t / 0.4 - 1e-9)
        const idx = ((Math.round(beat / 0.4) % 40) + 40) % 40
        st.beat = beat
        st.recipe = LAND_RECIPES[idx]
        st.elapsed = 0
        st.notified = false
        st.stage = beat - st.t > 1e-4 ? 'waiting' : 'landing'
      }
    } else {
      st.notified = false
      if (st.stage === 'home' || st.stage === 'landing' || st.stage === 'waiting') {
        st.stage = 'opening'
        st.elapsed = 0
      }
    }
  }, [assembled])

  useEffect(() => {
    const canvas = canvasRef.current
    if (!canvas) return
    const ctx = canvas.getContext('2d')
    if (!ctx) return

    const reducedMotion = window.matchMedia('(prefers-reduced-motion: reduce)').matches
    if (reducedMotion) {
      stateRef.current.stage = 'home'
    }

    let raf = 0
    let lastTime = performance.now()
    let cachedFill = ''
    let sprites: DropSprite[] = []

    const render = (now: number) => {
      const dt = Math.min(0.05, Math.max(0, (now - lastTime) / 1000))
      lastTime = now

      const st = stateRef.current

      if (reducedMotion) {
        st.stage = 'home'
        if (assembledRef.current && !st.notified) {
          st.notified = true
          onAssembledRef.current?.()
        }
      } else if (st.stage === 'flight') {
        st.t = (st.t + dt) % 16
      } else if (st.stage === 'waiting') {
        st.t += dt
        if (st.t >= st.beat) {
          st.elapsed = st.t - st.beat
          st.t = st.beat % 16
          st.stage = 'landing'
        }
      } else if (st.stage === 'landing') {
        st.elapsed += dt
        const T = st.recipe[0]
        if (st.elapsed >= T) {
          st.stage = 'home'
          st.elapsed = T
          if (assembledRef.current && !st.notified) {
            st.notified = true
            onAssembledRef.current?.()
          }
        }
      } else if (st.stage === 'opening') {
        st.elapsed += dt
        if (st.elapsed >= 2.5) {
          st.t = st.elapsed - 2.5
          st.stage = 'flight'
        }
      }

      const w = canvas.clientWidth
      const h = canvas.clientHeight
      if (w > 0 && h > 0) {
        const dpr = Math.min(window.devicePixelRatio || 1, 3)
        const targetW = Math.round(w * dpr)
        const targetH = Math.round(h * dpr)
        if (canvas.width !== targetW || canvas.height !== targetH) {
          canvas.width = targetW
          canvas.height = targetH
        }

        ctx.setTransform(1, 0, 0, 1, 0, 0)
        ctx.clearRect(0, 0, canvas.width, canvas.height)
        ctx.setTransform(dpr, 0, 0, dpr, 0, 0)
        ctx.imageSmoothingEnabled = true
        ctx.imageSmoothingQuality = 'high'

        let framing = 0.84
        let poses: { i: number; x: number; y: number; z: number; angle: number; size: number }[]

        if (st.stage === 'home') {
          framing = 1.0
          poses = [0, 1, 2, 3].map((i) => ({
            i,
            x: HOME_POS[i].x,
            y: HOME_POS[i].y,
            z: 0,
            angle: 0,
            size: HOME_SCALE,
          }))
        } else if (st.stage === 'landing') {
          const s = clamp(st.elapsed / st.recipe[0])
          framing = 0.84 + 0.16 * smooth((s - 0.3) / 0.58)
          poses = [0, 1, 2, 3].map((i) => ({
            i,
            ...transitionPose(i, st.recipe, st.beat, 1, s),
          }))
        } else if (st.stage === 'opening') {
          const u = clamp(st.elapsed / 2.5) * 2.5
          const T = OPEN_RECIPE[0]
          const s = clamp(1 - (u + (T - 2.5) * smooth(u / 2.5)) / T)
          framing = 0.84 + 0.16 * smooth((s - 0.3) / 0.58)
          poses = [0, 1, 2, 3].map((i) => ({
            i,
            ...transitionPose(i, OPEN_RECIPE, 0, -1, s),
          }))
        } else {
          poses = [0, 1, 2, 3].map((i) => ({
            i,
            ...flightPose(i, st.t),
          }))
        }

        const K = Math.min(w / 351, h / 325) * framing * ZOOM
        const isDark = themeRef.current === 'dark'
        const fill = isDark ? '#f5f5f7' : '#09090b'
        if (fill !== cachedFill) {
          cachedFill = fill
          sprites = buildDropSprites(fill)
        }

        poses.sort((a, b) => a.z - b.z)

        for (const p of poses) {
          const meta = DROP_META[p.i]
          const sprite = sprites[p.i]
          if (!sprite) continue
          ctx.save()
          ctx.translate(w / 2 + K * p.x, h / 2 + K * p.y)
          ctx.rotate(p.angle)
          ctx.scale(K * p.size, K * p.size)
          ctx.drawImage(
            sprite.canvas,
            meta.x0 - meta.cx - sprite.pad,
            meta.y0 - meta.cy - sprite.pad,
            sprite.canvas.width / sprite.scale,
            sprite.canvas.height / sprite.scale,
          )
          ctx.restore()
        }
      }

      raf = requestAnimationFrame(render)
    }

    raf = requestAnimationFrame(render)
    return () => cancelAnimationFrame(raf)
  }, [])

  return (
    <div
      role="img"
      aria-label="Логотип System1"
      className={cn('relative flex items-center justify-center select-none', className)}
      style={{ height }}
    >
      <canvas ref={canvasRef} className="h-full w-full" />
    </div>
  )
}
