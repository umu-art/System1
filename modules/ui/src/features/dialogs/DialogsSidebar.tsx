import { Check, ChevronDown, GitBranch, Plus, Search, X } from 'lucide-react'
import { Popover } from 'radix-ui'
import { useState } from 'react'
import type { DialogDto, DialogStatus, ServiceClientDto, WorkflowRunDto } from 's1-ui-api'
import { Button, Input, StatusDot } from '@/components/ui'
import { cn, formatTime, getInitials, lastActivityAt, shortUuid } from '@/lib/utils'

export function DialogsSidebar({
  dialogs,
  totalDialogs,
  isLoading,
  selectedDialogId,
  onSelectDialog,
  statusFilter,
  onStatusFilterChange,
  threadSearch,
  onThreadSearchChange,
  focusedClientId,
  focusedClient,
  onClearFocusedClient,
  clientMap,
  activeRunByDialog,
  canCreateDialog,
  onOpenCreate,
}: {
  dialogs: DialogDto[]
  totalDialogs: number
  isLoading: boolean
  selectedDialogId: string
  onSelectDialog: (id: string) => void
  statusFilter: DialogStatus | ''
  onStatusFilterChange: (val: DialogStatus | '') => void
  threadSearch: string
  onThreadSearchChange: (val: string) => void
  focusedClientId: string | null
  focusedClient: ServiceClientDto | undefined
  onClearFocusedClient: () => void
  clientMap: Map<string, ServiceClientDto>
  activeRunByDialog?: Map<string, WorkflowRunDto>
  canCreateDialog: boolean
  onOpenCreate: () => void
}) {
  const [filterOpen, setFilterOpen] = useState(false)

  return (
    <div className="flex w-80 shrink-0 flex-col border-r border-border bg-sidebar">
      <div className="space-y-2 border-b border-border p-3">
        <div className="flex items-center justify-between gap-2">
          <Popover.Root open={filterOpen} onOpenChange={setFilterOpen}>
            <Popover.Trigger asChild>
              <button
                type="button"
                className="flex h-8 flex-1 items-center justify-between gap-2 rounded-lg border border-border-strong bg-surface px-3 text-xs font-medium text-foreground transition-colors hover:border-foreground/40 cursor-pointer"
              >
                <span className="truncate">
                  {statusFilter === ''
                    ? `Все диалоги (${totalDialogs})`
                    : statusFilter === 'active'
                      ? 'Активные'
                      : 'Бот заблокирован'}
                </span>
                <ChevronDown className="h-3.5 w-3.5 shrink-0 text-muted" />
              </button>
            </Popover.Trigger>
            <Popover.Portal>
              <Popover.Content
                align="start"
                sideOffset={6}
                className="z-50 w-56 rounded-xl border border-border-strong bg-surface p-1.5 shadow-2xl animate-in fade-in-0 zoom-in-95 duration-100"
              >
                {(
                  [
                    ['', `Все диалоги (${totalDialogs})`],
                    ['active', 'Активные'],
                    ['client_blocked_bot', 'Бот заблокирован'],
                  ] as const
                ).map(([val, label]) => (
                  <button
                    key={val || 'all'}
                    type="button"
                    onClick={() => {
                      onStatusFilterChange(val)
                      setFilterOpen(false)
                    }}
                    className={cn(
                      'flex w-full items-center justify-between rounded-lg px-2.5 py-1.5 text-left text-xs transition-colors cursor-pointer',
                      statusFilter === val
                        ? 'bg-elevated font-medium text-foreground'
                        : 'text-secondary hover:bg-subtle hover:text-foreground',
                    )}
                  >
                    <span>{label}</span>
                    {statusFilter === val && <Check className="h-3.5 w-3.5" />}
                  </button>
                ))}
              </Popover.Content>
            </Popover.Portal>
          </Popover.Root>
          {canCreateDialog && (
            <Button size="sm" variant="secondary" onClick={onOpenCreate} title="Новый диалог">
              <Plus className="h-3.5 w-3.5" />
            </Button>
          )}
        </div>

        <div className="relative">
          <Search className="pointer-events-none absolute left-2.5 top-2 h-3.5 w-3.5 text-muted" />
          <Input
            value={threadSearch}
            onChange={(e) => onThreadSearchChange(e.target.value)}
            placeholder="Поиск по клиенту или ID…"
            className="h-7 pl-8 text-xs"
          />
        </div>

        {focusedClientId && (
          <div className="flex items-center justify-between gap-2 rounded-lg border border-border-strong bg-elevated px-2.5 py-1.5 text-[11px]">
            <span className="truncate text-secondary">
              Клиент:{' '}
              <span className="font-medium text-foreground">
                {focusedClient?.displayName ?? shortUuid(focusedClientId)}
              </span>
            </span>
            <button
              type="button"
              onClick={onClearFocusedClient}
              className="rounded p-0.5 text-muted hover:text-foreground cursor-pointer"
              title="Показать диалоги всех клиентов"
            >
              <X className="h-3 w-3" />
            </button>
          </div>
        )}
      </div>

      <div className="flex-1 divide-y divide-border overflow-y-auto">
        {isLoading && <div className="p-6 text-center text-xs text-muted">Загрузка диалогов…</div>}
        {!isLoading && dialogs.length === 0 && (
          <div className="p-6 text-center text-xs text-muted">
            {totalDialogs === 0 ? 'У сервиса пока нет диалогов' : 'Совпадений не найдено'}
          </div>
        )}
        {dialogs.map((d) => {
          const active = d.id === selectedDialogId
          const cid = d.clientIds?.[0]
          const client = cid ? clientMap.get(cid) : undefined
          const displayLabel =
            client?.displayName || (cid ? `Клиент ${shortUuid(cid)}` : 'Без клиента')
          const activeRun = activeRunByDialog?.get(d.id)

          return (
            <button
              key={d.id}
              type="button"
              onClick={() => onSelectDialog(d.id)}
              className={cn(
                'relative flex w-full items-start gap-3 px-3.5 py-3 text-left transition-colors cursor-pointer',
                active ? 'bg-elevated' : 'hover:bg-subtle/70',
              )}
            >
              {active && (
                <span className="absolute inset-y-1.5 left-0 w-0.5 rounded-r bg-domain-scenario" />
              )}
              <div className="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg border border-border-strong bg-surface font-mono text-[10px] font-semibold text-foreground">
                {getInitials(client?.displayName, undefined, 'КЛ')}
              </div>
              <div className="min-w-0 flex-1 space-y-1">
                <div className="flex items-center justify-between gap-2">
                  <span className="truncate text-xs font-medium text-foreground">
                    {displayLabel}
                  </span>
                  <span className="shrink-0 font-mono text-[10px] text-muted tabular-nums">
                    {formatTime(lastActivityAt(d))}
                  </span>
                </div>
                <div className="flex items-center justify-between gap-2">
                  <span className="truncate font-mono text-[10px] text-muted">
                    #{shortUuid(d.id)}
                  </span>
                  <div className="flex shrink-0 items-center gap-1.5">
                    {activeRun && (
                      <span
                        title={`Активный сценарий: ${activeRun.status === 'waiting_payment' ? 'ожидает оплату' : 'ожидает ответ'}${activeRun.blockId ? ` (${activeRun.blockId})` : ''}`}
                        className="inline-flex items-center gap-1 rounded-full border border-domain-scenario/30 bg-domain-scenario/12 px-1.5 py-0.5 font-mono text-[9px] text-domain-scenario"
                      >
                        <GitBranch className="h-2.5 w-2.5" />
                        <span>{activeRun.status === 'waiting_payment' ? 'оплата' : 'сценарий'}</span>
                      </span>
                    )}
                    <span className="inline-flex items-center gap-1 font-mono text-[10px] text-muted">
                      <StatusDot
                        tone={d.status === 'active' ? 'analytics' : 'danger'}
                        className="h-1.5 w-1.5"
                      />
                      {d.status === 'active' ? 'активен' : 'блок'}
                    </span>
                  </div>
                </div>
              </div>
            </button>
          )
        })}
      </div>
    </div>
  )
}
