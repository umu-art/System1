import { LogOut, UserRound } from 'lucide-react'
import { Popover } from 'radix-ui'
import { useState } from 'react'
import { useLogout, useMe } from '@/lib/auth'

export function ProfileMenu() {
  const { data: me } = useMe()
  const logout = useLogout()
  const [open, setOpen] = useState(false)
  const [busy, setBusy] = useState(false)

  const name = [me?.firstName, me?.lastName].filter(Boolean).join(' ')

  return (
    <Popover.Root open={open} onOpenChange={setOpen}>
      <Popover.Trigger asChild>
        <button
          type="button"
          title="Профиль"
          className="inline-flex h-8 w-8 items-center justify-center rounded-lg border border-border bg-surface text-secondary transition-colors hover:border-border-strong hover:text-foreground cursor-pointer"
        >
          <UserRound className="h-4 w-4" />
        </button>
      </Popover.Trigger>
      <Popover.Portal>
        <Popover.Content
          align="end"
          sideOffset={6}
          className="z-50 w-60 rounded-xl border border-border-strong bg-surface p-1.5 shadow-2xl animate-in fade-in-0 zoom-in-95 duration-100"
        >
          <div className="px-2.5 py-2">
            {name && <div className="truncate text-xs font-medium text-foreground">{name}</div>}
            <div className="truncate text-xs text-muted">{me?.email}</div>
          </div>
          <div className="mt-1 border-t border-border pt-1">
            <button
              type="button"
              disabled={busy}
              onClick={async () => {
                setBusy(true)
                await logout()
              }}
              className="flex w-full items-center gap-2 rounded-lg px-2.5 py-1.5 text-left text-xs text-secondary transition-colors hover:bg-subtle hover:text-foreground disabled:opacity-50 cursor-pointer"
            >
              <LogOut className="h-3.5 w-3.5" />
              Выйти
            </button>
          </div>
        </Popover.Content>
      </Popover.Portal>
    </Popover.Root>
  )
}
