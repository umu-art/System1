import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  AlertTriangle,
  Check,
  CheckCircle2,
  ChevronDown,
  Plus,
  Send,
  Terminal,
  Trash2,
} from 'lucide-react'
import { Popover } from 'radix-ui'
import { useEffect, useState, type FormEvent } from 'react'
import type { DialogStatus, MessageDirection } from 's1-ui-api'
import { Badge, Button, Card, Input, Label, Modal, StatusDot, Textarea } from '@/components/ui'
import { dialogsApi, messagesApi } from '@/lib/api'
import { useAppState } from '@/lib/app-state'
import { setDebugDrawerOpen } from '@/lib/debug-log'
import { cn, formatDateTime, formatTime, shortUuid } from '@/lib/utils'
import { toast } from 'sonner'

export function DialogsPage() {
  const queryClient = useQueryClient()
  const { activeServiceId, activeService } = useAppState()

  const [statusFilter, setStatusFilter] = useState<DialogStatus | ''>('')
  const [filterOpen, setFilterOpen] = useState(false)
  const [selectedDialogId, setSelectedDialogId] = useState<string>('')
  const [createOpen, setCreateOpen] = useState(false)
  const [newClientId, setNewClientId] = useState('')

  const [direction, setDirection] = useState<MessageDirection>('outbound')
  const [msgText, setMsgText] = useState('')

  const dialogsQuery = useQuery({
    queryKey: ['dialogs', activeServiceId, statusFilter],
    enabled: Boolean(activeServiceId),
    queryFn: () =>
      dialogsApi.listDialogs({
        serviceId: activeServiceId,
        status: statusFilter || undefined,
        page: 0,
        size: 50,
      }),
  })

  const dialogs = dialogsQuery.data?.items ?? []

  useEffect(() => {
    if (dialogs.length === 0) {
      setSelectedDialogId('')
      return
    }
    if (!selectedDialogId || !dialogs.some((d) => d.id === selectedDialogId)) {
      setSelectedDialogId(dialogs[0].id)
    }
  }, [dialogs, selectedDialogId])

  const selectedDialog = dialogs.find((d) => d.id === selectedDialogId)

  const messagesQuery = useQuery({
    queryKey: ['messages', activeServiceId, selectedDialogId],
    enabled: Boolean(activeServiceId && selectedDialogId),
    queryFn: () =>
      messagesApi.listMessages({
        serviceId: activeServiceId,
        dialogId: selectedDialogId,
        page: 0,
        size: 100,
      }),
  })

  const messages = [...(messagesQuery.data?.items ?? [])].reverse()

  const createDialogMutation = useMutation({
    mutationFn: () =>
      dialogsApi.createDialog({
        createDialogRequest: {
          clientId: newClientId.trim(),
          serviceId: activeServiceId,
          type: 'private',
        },
      }),
    onSuccess: (created) => {
      toast.success(`Диалог ${shortUuid(created.id)} создан`)
      setCreateOpen(false)
      setNewClientId('')
      setSelectedDialogId(created.id)
      void queryClient.invalidateQueries({ queryKey: ['dialogs', activeServiceId] })
    },
  })

  const deleteDialogMutation = useMutation({
    mutationFn: (id: string) =>
      dialogsApi.deleteDialog({ id, serviceId: activeServiceId }),
    onSuccess: () => {
      window.location.reload()
    },
  })

  const sendMessageMutation = useMutation({
    mutationFn: () =>
      messagesApi.createMessage({
        createMessageRequest: {
          dialogId: selectedDialogId,
          clientId:
            direction === 'inbound' ? selectedDialog?.clientIds?.[0] : undefined,
          direction,
          text: msgText.trim(),
        },
      }),
    onSuccess: () => {
      toast.success(direction === 'outbound' ? 'Ответ сохранён и отправлен в очередь' : 'Входящее сообщение сохранено')
      setMsgText('')
      void queryClient.invalidateQueries({
        queryKey: ['messages', activeServiceId, selectedDialogId],
      })
    },
  })

  const markProcessedMutation = useMutation({
    mutationFn: (messageId: string) =>
      messagesApi.markMessageProcessed({ messageRequest: { messageId } }),
    onSuccess: () => {
      toast.success('Сообщение отмечено обработанным')
      void queryClient.invalidateQueries({
        queryKey: ['messages', activeServiceId, selectedDialogId],
      })
    },
  })

  const handleCreateDialog = (e: FormEvent) => {
    e.preventDefault()
    if (!newClientId.trim() || !activeServiceId) return
    createDialogMutation.mutate()
  }

  const handleSend = (e: FormEvent) => {
    e.preventDefault()
    if (!selectedDialogId || !msgText.trim()) return
    sendMessageMutation.mutate()
  }

  if (!activeServiceId) {
    return (
      <div className="p-6">
        <Card className="p-10 text-center text-xs text-muted">
          Выберите активный сервис в сайдбаре.
        </Card>
      </div>
    )
  }

  if (dialogsQuery.isError) {
    return (
      <div className="mx-auto max-w-4xl p-6">
        <Card className="p-8">
          <div className="flex flex-col items-start gap-4 sm:flex-row sm:items-center sm:justify-between">
            <div className="flex items-start gap-3">
              <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0 text-domain-danger" />
              <div>
                <p className="text-sm font-medium text-foreground">
                  Не удалось загрузить диалоги сервиса «{activeService?.name}»
                </p>
                <p className="mt-0.5 font-mono text-xs text-muted">
                  GET /api/dialogs/dialog/list вернул ошибку — подробности в API Debug Log
                </p>
              </div>
            </div>
            <div className="flex items-center gap-2">
              <Button size="sm" variant="secondary" onClick={() => setDebugDrawerOpen(true)}>
                <Terminal className="h-3.5 w-3.5" />
                Открыть лог
              </Button>
              <Button size="sm" onClick={() => void dialogsQuery.refetch()}>
                Повторить
              </Button>
            </div>
          </div>
        </Card>
      </div>
    )
  }

  return (
    <div className="flex h-full min-h-0">
      {/* Left: Dialogs list */}
      <div className="flex w-80 shrink-0 flex-col border-r border-border bg-sidebar">
        <div className="flex items-center justify-between gap-2 border-b border-border p-3">
          <Popover.Root open={filterOpen} onOpenChange={setFilterOpen}>
            <Popover.Trigger asChild>
              <button
                type="button"
                className="flex h-8 flex-1 items-center justify-between gap-2 rounded-lg border border-border-strong bg-surface px-3 text-xs font-medium text-foreground transition-colors hover:border-foreground/40 cursor-pointer"
              >
                <span className="truncate">
                  {statusFilter === ''
                    ? `Все диалоги (${dialogs.length})`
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
                className="z-50 w-56 rounded-xl border border-border-strong bg-surface p-1.5 shadow-xl animate-in fade-in-0 zoom-in-95 duration-100"
              >
                {(
                  [
                    ['', `Все диалоги (${dialogs.length})`],
                    ['active', 'Активные'],
                    ['client_blocked_bot', 'Бот заблокирован'],
                  ] as const
                ).map(([val, label]) => (
                  <button
                    key={val || 'all'}
                    type="button"
                    onClick={() => {
                      setStatusFilter(val)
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
          <Button size="sm" variant="secondary" onClick={() => setCreateOpen(true)}>
            <Plus className="h-3.5 w-3.5" />
          </Button>
        </div>

        <div className="flex-1 overflow-y-auto divide-y divide-border">
          {dialogsQuery.isLoading && (
            <div className="p-6 text-center text-xs text-muted">Загрузка…</div>
          )}
          {!dialogsQuery.isLoading && dialogs.length === 0 && (
            <div className="p-6 text-center text-xs text-muted">
              У сервиса пока нет диалогов
            </div>
          )}
          {dialogs.map((d) => {
            const active = d.id === selectedDialogId
            return (
              <button
                key={d.id}
                type="button"
                onClick={() => setSelectedDialogId(d.id)}
                className={cn(
                  'flex w-full flex-col gap-1.5 px-4 py-3 text-left transition-colors cursor-pointer',
                  active ? 'bg-elevated' : 'hover:bg-subtle',
                )}
              >
                <div className="flex items-center justify-between gap-2">
                  <div className="flex items-center gap-2 min-w-0">
                    <StatusDot tone={d.status === 'active' ? 'analytics' : 'danger'} />
                    <span className="truncate font-mono text-xs font-medium text-foreground">
                      {shortUuid(d.id)}
                    </span>
                  </div>
                  <span className="shrink-0 font-mono text-[10px] text-muted tabular-nums">
                    {formatTime(d.lastMessageAt ?? d.created)}
                  </span>
                </div>
                <div className="flex items-center justify-between gap-2 font-mono text-[10px] text-muted">
                  <span>client: {shortUuid(d.clientIds?.[0])}</span>
                  <span>{d.status}</span>
                </div>
              </button>
            )
          })}
        </div>
      </div>

      {/* Right: Messages + Composer */}
      <div className="flex min-w-0 flex-1 flex-col bg-background">
        {selectedDialog ? (
          <>
            <div className="flex items-center justify-between gap-3 border-b border-border px-5 py-3">
              <div className="min-w-0">
                <div className="flex items-center gap-2">
                  <span className="font-mono text-xs font-semibold text-foreground">
                    {selectedDialog.id}
                  </span>
                  <Badge variant={selectedDialog.status === 'active' ? 'analytics' : 'danger'}>
                    {selectedDialog.status}
                  </Badge>
                </div>
                <p className="mt-0.5 font-mono text-[11px] text-muted">
                  Создан: {formatDateTime(selectedDialog.created)} · client:{' '}
                  {selectedDialog.clientIds?.[0] ?? '—'}
                </p>
              </div>
              <Button
                size="sm"
                variant="ghost"
                onClick={() => deleteDialogMutation.mutate(selectedDialog.id)}
              >
                <Trash2 className="h-3.5 w-3.5 text-domain-danger" />
              </Button>
            </div>

            <div className="flex-1 space-y-3 overflow-y-auto p-5">
              {messagesQuery.isLoading && (
                <div className="py-10 text-center text-xs text-muted">Загрузка сообщений…</div>
              )}
              {!messagesQuery.isLoading && messages.length === 0 && (
                <div className="py-10 text-center text-xs text-muted">
                  В этом диалоге пока нет сообщений
                </div>
              )}
              {messages.map((m) => {
                const isOutbound = m.direction === 'outbound'
                return (
                  <div
                    key={m.id}
                    className={cn('flex flex-col gap-1', isOutbound ? 'items-end' : 'items-start')}
                  >
                    <div
                      className={cn(
                        'max-w-lg rounded-xl px-4 py-2.5 text-sm leading-relaxed',
                        isOutbound
                          ? 'bg-inverted text-inverted-foreground'
                          : 'border border-border bg-surface text-foreground',
                      )}
                    >
                      {m.text}
                    </div>
                    <div className="flex items-center gap-2 px-1 font-mono text-[10px] text-muted">
                      <span>{m.direction}</span>
                      {m.processingStatus && (
                        <span>proc: {m.processingStatus}</span>
                      )}
                      {m.deliveryStatus && (
                        <span>deliv: {m.deliveryStatus}</span>
                      )}
                      <span className="tabular-nums">{formatTime(m.created)}</span>
                      {m.direction === 'inbound' && m.processingStatus !== 'processed' && (
                        <button
                          type="button"
                          onClick={() => markProcessedMutation.mutate(m.id)}
                          className="inline-flex items-center gap-1 text-foreground hover:underline cursor-pointer"
                        >
                          <CheckCircle2 className="h-3 w-3" />
                          processed
                        </button>
                      )}
                    </div>
                  </div>
                )
              })}
            </div>

            <form
              onSubmit={handleSend}
              className="border-t border-border bg-sidebar p-4 space-y-2.5"
            >
              <div className="flex items-center gap-2">
                <select
                  value={direction}
                  onChange={(e) => setDirection(e.target.value as MessageDirection)}
                  className="h-8 rounded-lg border border-border-strong bg-surface px-2.5 font-mono text-xs text-foreground focus:outline-none cursor-pointer"
                >
                  <option value="outbound">outbound (ответ сервиса)</option>
                  <option value="inbound">inbound (от клиента)</option>
                </select>
                <span className="font-mono text-[11px] text-muted">
                  POST /api/dialogs/message
                </span>
              </div>
              <div className="flex items-end gap-2">
                <Textarea
                  value={msgText}
                  onChange={(e) => setMsgText(e.target.value)}
                  placeholder="Текст сообщения…"
                  className="min-h-[44px] max-h-32 resize-none py-2.5"
                />
                <Button
                  type="submit"
                  disabled={!msgText.trim() || sendMessageMutation.isPending}
                  className="h-[44px] shrink-0"
                >
                  <Send className="h-3.5 w-3.5" />
                  Отправить
                </Button>
              </div>
            </form>
          </>
        ) : (
          <div className="flex flex-1 items-center justify-center text-xs text-muted">
            Выберите диалог слева или создайте новый
          </div>
        )}
      </div>

      <Modal
        open={createOpen}
        onOpenChange={setCreateOpen}
        title="Создать диалог"
        description="POST /api/dialogs/dialog"
      >
        <form onSubmit={handleCreateDialog} className="space-y-4">
          <div className="space-y-1.5">
            <Label>Client UUID</Label>
            <Input
              required
              value={newClientId}
              onChange={(e) => setNewClientId(e.target.value)}
              placeholder="UUID клиента"
            />
          </div>
          <div className="flex justify-end gap-2 pt-2">
            <Button type="button" variant="ghost" onClick={() => setCreateOpen(false)}>
              Отмена
            </Button>
            <Button type="submit" disabled={createDialogMutation.isPending}>
              Создать
            </Button>
          </div>
        </form>
      </Modal>
    </div>
  )
}
