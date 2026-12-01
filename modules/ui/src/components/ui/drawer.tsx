import { X } from 'lucide-react'
import { AnimatePresence, motion } from 'motion/react'
import { Dialog } from 'radix-ui'
import type { ReactNode } from 'react'
import { cn } from '@/lib/utils'

export interface SlideOverDrawerProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  title: string
  subtitle?: string
  badge?: ReactNode
  headerExtra?: ReactNode
  footer?: ReactNode
  children: ReactNode
  className?: string
}

/**
 * Правый выдвижной инспектор (Linear / Attio / Resend pattern).
 * Сохраняет контекст основного списка видимым сбоку.
 */
export function SlideOverDrawer({
  open,
  onOpenChange,
  title,
  subtitle,
  badge,
  headerExtra,
  footer,
  children,
  className,
}: SlideOverDrawerProps) {
  return (
    <Dialog.Root open={open} onOpenChange={onOpenChange}>
      <AnimatePresence>
        {open && (
          <Dialog.Portal forceMount>
            <Dialog.Overlay asChild>
              <motion.div
                initial={{ opacity: 0 }}
                animate={{ opacity: 1 }}
                exit={{ opacity: 0 }}
                transition={{ duration: 0.16 }}
                className="fixed inset-0 z-50 bg-black/40 backdrop-blur-[1px]"
              />
            </Dialog.Overlay>
            <Dialog.Content asChild>
              <motion.div
                initial={{ x: 44, opacity: 0.6 }}
                animate={{ x: 0, opacity: 1 }}
                exit={{ x: 44, opacity: 0 }}
                transition={{ type: 'spring', stiffness: 420, damping: 38 }}
                className={cn(
                  'fixed inset-y-0 right-0 z-50 flex w-full max-w-[540px] flex-col border-l border-border-strong bg-surface text-foreground shadow-[var(--shadow-drawer)] focus:outline-none',
                  className,
                )}
              >
                <div className="shrink-0 border-b border-border px-5 py-4">
                  <div className="flex items-start justify-between gap-3">
                    <div className="min-w-0 flex-1">
                      <div className="flex flex-wrap items-center gap-2">
                        <Dialog.Title className="truncate text-base font-semibold tracking-tight text-foreground">
                          {title}
                        </Dialog.Title>
                        {badge}
                      </div>
                      {subtitle && (
                        <Dialog.Description className="mt-1 truncate font-mono text-[11px] text-muted">
                          {subtitle}
                        </Dialog.Description>
                      )}
                    </div>
                    <Dialog.Close className="shrink-0 rounded-lg border border-transparent p-1.5 text-muted transition-colors hover:border-border hover:bg-elevated hover:text-foreground cursor-pointer">
                      <X className="h-4 w-4" />
                    </Dialog.Close>
                  </div>
                  {headerExtra && <div className="mt-3.5">{headerExtra}</div>}
                </div>

                <div className="min-h-0 flex-1 overflow-y-auto px-5 py-4">{children}</div>

                {footer && (
                  <div className="shrink-0 border-t border-border bg-sidebar/80 px-5 py-3">
                    {footer}
                  </div>
                )}
              </motion.div>
            </Dialog.Content>
          </Dialog.Portal>
        )}
      </AnimatePresence>
    </Dialog.Root>
  )
}
