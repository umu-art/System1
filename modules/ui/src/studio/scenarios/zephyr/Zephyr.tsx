import { useEffect, useRef, useState } from 'react'
import { animate } from './animation'
import { frame, type Mood } from './motion'

export function Zephyr({ mood, size }: { mood: Mood; size: number }) {
  const svg = useRef<SVGSVGElement>(null)
  const [pose, setPose] = useState(() => frame('idle', 0))

  useEffect(() => {
    if (svg.current) return animate(svg.current, mood, (state, time) => setPose(frame(state, time)))
  }, [mood])

  return (
    <svg
      ref={svg}
      viewBox="0 0 24 24"
      width={size}
      height={size}
      aria-hidden="true"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.7"
      strokeLinecap="round"
      strokeLinejoin="round"
    >
      <g transform={pose.transform}>
        <path d={pose.body} />
        <path d={pose.eyes} opacity={pose.opacity} />
        {pose.tick && <path d={pose.tick} />}
        {pose.blush > 0 && (
          <path d="M6.8 14.4h1.4 M14.5 14.4h1.4" stroke="#ff9eac" opacity={pose.blush} />
        )}
      </g>
    </svg>
  )
}
