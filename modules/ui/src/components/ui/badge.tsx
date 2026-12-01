import { cva, type VariantProps } from 'class-variance-authority'
import type { HTMLAttributes } from 'react'
import { cn } from '@/lib/utils'

const badgeVariants = cva(
  'inline-flex items-center gap-1.5 rounded-full px-2.5 py-0.5 text-[11px] font-medium tracking-tight border transition-colors',
  {
    variants: {
      variant: {
        default: 'bg-elevated text-secondary border-border',
        inverted: 'bg-inverted text-inverted-foreground border-transparent',
        outline: 'bg-transparent text-secondary border-border-strong',
        platform: 'bg-domain-platform/12 text-domain-platform border-domain-platform/25',
        scenario: 'bg-domain-scenario/12 text-domain-scenario border-domain-scenario/25',
        copilot: 'bg-domain-copilot/12 text-domain-copilot border-domain-copilot/25',
        analytics: 'bg-domain-analytics/12 text-domain-analytics border-domain-analytics/25',
        ui: 'bg-domain-ui/12 text-domain-ui border-domain-ui/25',
        danger: 'bg-domain-danger/12 text-domain-danger border-domain-danger/25',
      },
    },
    defaultVariants: {
      variant: 'default',
    },
  },
)

export interface BadgeProps
  extends HTMLAttributes<HTMLSpanElement>,
    VariantProps<typeof badgeVariants> {}

export function Badge({ className, variant, ...props }: BadgeProps) {
  return <span className={cn(badgeVariants({ variant }), className)} {...props} />
}

export function StatusDot({
  tone = 'analytics',
  pulse = false,
  className,
}: {
  tone?: 'analytics' | 'scenario' | 'danger' | 'platform' | 'copilot' | 'muted'
  pulse?: boolean
  className?: string
}) {
  const toneClass: Record<string, string> = {
    analytics: 'bg-domain-analytics',
    scenario: 'bg-domain-scenario',
    danger: 'bg-domain-danger',
    platform: 'bg-domain-platform',
    copilot: 'bg-domain-copilot',
    muted: 'bg-muted',
  }

  return (
    <span className={cn('relative inline-flex h-2 w-2 shrink-0', className)}>
      {pulse && (
        <span
          className={cn(
            'absolute inline-flex h-full w-full animate-ping rounded-full opacity-75',
            toneClass[tone],
          )}
        />
      )}
      <span className={cn('relative inline-flex h-2 w-2 rounded-full', toneClass[tone])} />
    </span>
  )
}
