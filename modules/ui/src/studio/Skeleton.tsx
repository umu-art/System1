import type { CSSProperties } from 'react'
import s from './Skeleton.module.css'

type Props = {
  width?: CSSProperties['width']
  height?: CSSProperties['height']
  radius?: CSSProperties['borderRadius']
  className?: string
  style?: CSSProperties
}

export function Skeleton({ width, height, radius, className, style }: Props) {
  return (
    <span
      aria-hidden="true"
      className={className ? `${s.shape} ${className}` : s.shape}
      style={{ width, height, borderRadius: radius, ...style }}
    />
  )
}
