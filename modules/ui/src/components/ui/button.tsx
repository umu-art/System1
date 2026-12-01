import { cva, type VariantProps } from 'class-variance-authority'
import type { ButtonHTMLAttributes } from 'react'
import { cn } from '@/lib/utils'

const buttonVariants = cva(
  'inline-flex items-center justify-center gap-2 whitespace-nowrap rounded-lg text-sm font-medium transition-all duration-150 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-foreground/30 disabled:pointer-events-none disabled:opacity-40 active:scale-[0.98] cursor-pointer',
  {
    variants: {
      variant: {
        primary:
          'bg-inverted text-inverted-foreground bezel-primary hover:brightness-95 dark:hover:brightness-105',
        secondary:
          'bg-elevated text-foreground hover:border-border-strong hover:bg-elevated/80 border border-border',
        outline:
          'border border-border-strong bg-surface/60 text-foreground hover:bg-elevated hover:border-foreground/25',
        ghost:
          'bg-transparent text-secondary hover:text-foreground hover:bg-elevated',
        danger:
          'bg-domain-danger/14 text-domain-danger border border-domain-danger/30 hover:bg-domain-danger/22',
      },
      size: {
        sm: 'h-8 px-3 text-xs',
        md: 'h-9 px-3.5 text-sm',
        lg: 'h-10 px-5 text-sm',
        icon: 'h-9 w-9 p-0',
      },
    },
    defaultVariants: {
      variant: 'primary',
      size: 'md',
    },
  },
)

export interface ButtonProps
  extends ButtonHTMLAttributes<HTMLButtonElement>,
    VariantProps<typeof buttonVariants> {}

export function Button({ className, variant, size, ...props }: ButtonProps) {
  return <button className={cn(buttonVariants({ variant, size }), className)} {...props} />
}
