import { cn } from '@/lib/utils'

export function System1Logo({
  height = 24,
  className,
}: {
  height?: number
  className?: string
}) {
  return (
    <img
      src="/system1-logo.png"
      alt="System1"
      style={{ height }}
      className={cn('w-auto select-none object-contain dark:invert', className)}
      draggable={false}
    />
  )
}
