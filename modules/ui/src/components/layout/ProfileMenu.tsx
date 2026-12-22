import { LogOut, PanelsTopLeft, UserRound } from 'lucide-react'
import { Popover } from 'radix-ui'
import { useContext, useState } from 'react'
import { toast } from 'sonner'
import { ConfirmDialog } from '@/components/ui'
import { logout, useMe } from '@/lib/auth'
import { OpenStudioContext } from '@/studio/version'

function hasUnfinishedText() {
  const editors = document.querySelectorAll<HTMLTextAreaElement | HTMLInputElement>(
    'textarea:not([readonly]), input[type="password"]',
  )
  return Array.from(editors).some((field) => field.value.length > 0)
}

export function ProfileMenu() {
  const { data: me } = useMe()
  const [open, setOpen] = useState(false)
  const [busy, setBusy] = useState(false)
  const [confirmSwitch, setConfirmSwitch] = useState(false)
  const openStudio = useContext(OpenStudioContext)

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
            {openStudio && (
              <button
                type="button"
                disabled={busy}
                onClick={() => {
                  setOpen(false)
                  if (hasUnfinishedText()) setConfirmSwitch(true)
                  else openStudio()
                }}
                className="flex w-full items-center gap-2 rounded-lg px-2.5 py-1.5 text-left text-xs text-secondary transition-colors hover:bg-subtle hover:text-foreground disabled:opacity-50 cursor-pointer"
              >
                <PanelsTopLeft className="h-3.5 w-3.5" />
                Открыть новый интерфейс
              </button>
            )}
            <button
              type="button"
              disabled={busy}
              onClick={async () => {
                setBusy(true)
                try {
                  await logout()
                } catch {
                  setBusy(false)
                  toast.error('Не удалось выйти. Попробуйте ещё раз.')
                }
              }}
              className="flex w-full items-center gap-2 rounded-lg px-2.5 py-1.5 text-left text-xs text-secondary transition-colors hover:bg-subtle hover:text-foreground disabled:opacity-50 cursor-pointer"
            >
              <LogOut className="h-3.5 w-3.5" />
              Выйти
            </button>
          </div>
        </Popover.Content>
      </Popover.Portal>
      {openStudio && (
        <ConfirmDialog
          open={confirmSwitch}
          onOpenChange={setConfirmSwitch}
          title="Перейти в новый интерфейс?"
          description="Неотправленный текст и несохранённые правки будут потеряны."
          cancelLabel="Остаться"
          confirmLabel="Перейти без сохранения"
          onConfirm={openStudio}
        />
      )}
    </Popover.Root>
  )
}
