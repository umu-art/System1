import { motion } from 'motion/react'
import type { ReactNode } from 'react'
import { cn } from '@/lib/utils'

export interface TabOption<T extends string> {
  value: T
  label: string
  badge?: string | number
  icon?: ReactNode
}

export function SegmentedTabs<T extends string>({
  options,
  value,
  onChange,
  layoutId,
  className,
}: {
  options: TabOption<T>[]
  value: T
  onChange: (val: T) => void
  layoutId: string
  className?: string
}) {
  return (
    <div
      className={cn(
        'inline-flex items-center gap-0.5 rounded-lg border border-border bg-subtle p-1',
        className,
      )}
    >
      {options.map((opt) => {
        const active = opt.value === value
        return (
          <button
            key={opt.value}
            type="button"
            onClick={() => onChange(opt.value)}
            className={cn(
              'relative inline-flex items-center gap-1.5 whitespace-nowrap rounded-md px-3 py-1.5 text-xs font-medium transition-colors cursor-pointer',
              active ? 'text-inverted-foreground' : 'text-secondary hover:text-foreground',
            )}
          >
            {active && (
              <motion.span
                layoutId={layoutId}
                transition={{ type: 'spring', stiffness: 460, damping: 34 }}
                className="absolute inset-0 rounded-md bg-inverted"
              />
            )}
            <span className="relative z-10 inline-flex items-center gap-1.5">
              {opt.icon}
              {opt.label}
              {opt.badge !== undefined && (
                <span
                  className={cn(
                    'rounded-full px-1.5 py-0.2 text-[10px] tabular-nums',
                    active
                      ? 'bg-inverted-foreground/15 text-inverted-foreground'
                      : 'bg-elevated text-muted',
                  )}
                >
                  {opt.badge}
                </span>
              )}
            </span>
          </button>
        )
      })}
    </div>
  )
}
