import { useMutation, useQueries, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  AlertTriangle,
  CheckCircle2,
  GitBranch,
  MessageSquare,
  PanelRight,
  Play,
  RefreshCw,
  Send,
  Terminal,
  Trash2,
} from 'lucide-react'
import { useEffect, useMemo, useRef, useState, type FormEvent } from 'react'
import {
  ResponseError,
  type DialogStatus,
  type MessageDeliveryStatus,
  type MessageDirection,
  type MessageProcessingStatus,
  type SendRestriction,
  type ServiceClientDto,
  type WorkflowRunDto,
} from 's1-ui-api'
import {
  Badge,
  Button,
  Card,
  ConfirmDialog,
  CopyChip,
  EmptyState,
  SegmentedTabs,
  StatusDot,
  Textarea,
} from '@/components/ui'
import { clientsApi, dialogsApi, getMessageRunSilent, messagesApi } from '@/lib/api'
import { useAppState } from '@/lib/app-state'
import { useCanUseAdminOperations } from '@/lib/auth'
import { setDebugDrawerOpen } from '@/lib/debug-log'
import { queryKeys } from '@/lib/query-keys'
import { upsertSessionRun, useSessionRuns } from '@/lib/session-runs'
import { cn, formatDateTime, formatTime, shortUuid } from '@/lib/utils'
import { toast } from 'sonner'
import { CreateDialogModal } from './CreateDialogModal'
import { DialogInspector } from './DialogInspector'
import { DialogsSidebar } from './DialogsSidebar'
import { StartDialogScenarioModal } from './StartDialogScenarioModal'

const PROCESSING_LABELS: Record<MessageProcessingStatus, string> = {
  pending: 'ожидает',
  processing: 'в обработке',
  processed: 'обработано',
}

const DELIVERY_LABELS: Record<MessageDeliveryStatus, string> = {
  pending: 'в очереди',
  sent: 'доставлено',
  failed: 'сбой отправки',
}

const SEND_RESTRICTION_LABELS: Record<SendRestriction, string> = {
  client_blocked_bot: 'Клиент заблокировал бота',
  client_blocked: 'Клиент заблокирован в сервисе',
  client_restricted: 'Отправка сообщений этому клиенту ограничена',
}

export function DialogsPage() {
  const queryClient = useQueryClient()
  const {
    activeServiceId,
    activeService,
    focusedClientId,
    clearFocusedClientId,
    focusedDialogId,
    clearFocusedDialogId,
    openScenarioRun,
  } = useAppState()
  const canUseAdminOperations = useCanUseAdminOperations()

  const [statusFilter, setStatusFilter] = useState<DialogStatus | ''>('')
  const [threadSearch, setThreadSearch] = useState('')
  const [selectedDialogId, setSelectedDialogId] = useState<string>('')
  const [inspectorOpen, setInspectorOpen] = useState(true)
  const [confirmDeleteOpen, setConfirmDeleteOpen] = useState(false)
  const [startScenarioOpen, setStartScenarioOpen] = useState(false)

  const [createOpen, setCreateOpen] = useState(false)
  const [manualUuidMode, setManualUuidMode] = useState(false)
  const [newClientId, setNewClientId] = useState('')

  const [direction, setDirection] = useState<MessageDirection>('outbound')
  const [msgText, setMsgText] = useState('')
  const [pendingMessage, setPendingMessage] = useState<{
    text: string
    direction: MessageDirection
  } | null>(null)
  const messagesScrollRef = useRef<HTMLDivElement>(null)
  const refetchTimerRef = useRef<number | null>(null)

  useEffect(() => {
    return () => {
      if (refetchTimerRef.current) {
        window.clearTimeout(refetchTimerRef.current)
      }
    }
  }, [])

  const clientsQuery = useQuery({
    queryKey: queryKeys.clients(activeServiceId),
    enabled: Boolean(activeServiceId),
    staleTime: 30_000,
    queryFn: () => clientsApi.listClients({ serviceId: activeServiceId, page: 0, size: 100 }),
  })

  const dialogsQuery = useQuery({
    queryKey: queryKeys.dialogs(activeServiceId, {
      status: statusFilter,
      clientId: focusedClientId,
    }),
    enabled: Boolean(activeServiceId),
    queryFn: () =>
      dialogsApi.listDialogs({
        serviceId: activeServiceId,
        clientId: focusedClientId || undefined,
        status: statusFilter || undefined,
        page: 0,
        size: 50,
      }),
  })

  const clients = clientsQuery.data?.items ?? []
  const clientMap = useMemo(
    () => new Map<string, ServiceClientDto>(clients.map((c) => [c.clientId, c])),
    [clients],
  )
  const focusedClient = focusedClientId ? clientMap.get(focusedClientId) : undefined

  const dialogs = dialogsQuery.data?.items ?? []

  const filteredDialogs = useMemo(() => {
    const q = threadSearch.trim().toLowerCase()
    if (!q) return dialogs
    return dialogs.filter((d) => {
      const client = d.clientIds?.[0] ? clientMap.get(d.clientIds[0]) : undefined
      return (
        d.id.toLowerCase().includes(q) ||
        (d.clientIds?.[0] ?? '').toLowerCase().includes(q) ||
        (client?.displayName.toLowerCase().includes(q) ?? false) ||
        (client?.phone ?? '').toLowerCase().includes(q)
      )
    })
  }, [clientMap, dialogs, threadSearch])

  useEffect(() => {
    if (!focusedDialogId) return
    if (focusedClientId) clearFocusedClientId()
    setSelectedDialogId(focusedDialogId)
    clearFocusedDialogId()
  }, [focusedDialogId, focusedClientId, clearFocusedClientId, clearFocusedDialogId])

  useEffect(() => {
    if (dialogsQuery.isLoading || focusedDialogId) return
    if (filteredDialogs.length === 0) {
      setSelectedDialogId('')
      return
    }
    if (!selectedDialogId || !filteredDialogs.some((d) => d.id === selectedDialogId)) {
      setSelectedDialogId(filteredDialogs[0].id)
    }
  }, [dialogsQuery.isLoading, filteredDialogs, focusedDialogId, selectedDialogId])

  const selectedDialog = dialogs.find((d) => d.id === selectedDialogId)
  const primaryClientId = selectedDialog?.clientIds?.[0]
  const primaryClient = primaryClientId ? clientMap.get(primaryClientId) : undefined
  const isSendRestricted = direction === 'outbound' && selectedDialog?.canSendMessage === false

  const messagesQuery = useQuery({
    queryKey: queryKeys.messages(activeServiceId, selectedDialogId),
    enabled: Boolean(activeServiceId && selectedDialogId),
    queryFn: () =>
      messagesApi.listMessages({
        serviceId: activeServiceId,
        dialogId: selectedDialogId,
        page: 0,
        size: 100,
      }),
  })

  const messages = useMemo(
    () => [...(messagesQuery.data?.items ?? [])].reverse(),
    [messagesQuery.data],
  )
  const inboundMessages = useMemo(
    () => messages.filter((m) => m.direction === 'inbound'),
    [messages],
  )

  const sessionRuns = useSessionRuns()

  const messageRunQueries = useQueries({
    queries: inboundMessages.map((m) => {
      const targetServiceId = activeServiceId
      const targetDialogId = selectedDialogId
      const targetClientId = primaryClientId
      return {
        queryKey: ['message-run', m.id, activeService?.ownerId || ''] as const,
        enabled: Boolean(selectedDialogId && activeService?.ownerId),
        staleTime: 30_000,
        queryFn: async () => {
          const run = await getMessageRunSilent(m.id, activeService?.ownerId)
          if (run) {
            upsertSessionRun(run, {
              serviceId: targetServiceId,
              dialogId: targetDialogId,
              clientId: targetClientId,
              messageId: m.id,
            })
          }
          return run
        },
      }
    }),
  })

  const messageRunMap = useMemo(() => {
    const map = new Map<string, WorkflowRunDto>()
    inboundMessages.forEach((m, idx) => {
      const run = messageRunQueries[idx]?.data
      if (run) {
        map.set(m.id, run)
      }
    })
    return map
  }, [inboundMessages, messageRunQueries])

  const dialogRuns = useMemo(() => {
    const byId = new Map<string, WorkflowRunDto>()
    for (const entry of sessionRuns) {
      if (
        entry.dialogId === selectedDialogId &&
        (!entry.serviceId || entry.serviceId === activeServiceId) &&
        !byId.has(entry.run.runId)
      ) {
        byId.set(entry.run.runId, entry.run)
      }
    }
    for (const run of messageRunMap.values()) {
      if (!byId.has(run.runId)) {
        byId.set(run.runId, run)
      }
    }
    return Array.from(byId.values())
  }, [sessionRuns, messageRunMap, selectedDialogId, activeServiceId])

  const activeDialogRun = useMemo(
    () => dialogRuns.find((r) => r.status === 'waiting_message' || r.status === 'waiting_payment'),
    [dialogRuns],
  )

  const activeRunByDialog = useMemo(() => {
    const map = new Map<string, WorkflowRunDto>()
    for (const entry of sessionRuns) {
      if (
        entry.dialogId &&
        (!entry.serviceId || entry.serviceId === activeServiceId) &&
        (entry.run.status === 'waiting_message' || entry.run.status === 'waiting_payment') &&
        !map.has(entry.dialogId)
      ) {
        map.set(entry.dialogId, entry.run)
      }
    }
    if (selectedDialogId && activeDialogRun && !map.has(selectedDialogId)) {
      map.set(selectedDialogId, activeDialogRun)
    }
    return map
  }, [sessionRuns, activeServiceId, selectedDialogId, activeDialogRun])

  const runsFetching = messageRunQueries.some((q) => q.isFetching)
  const runsLoading =
    messagesQuery.isLoading ||
    (inboundMessages.length > 0 &&
      messageRunQueries.some((q) => q.isLoading) &&
      dialogRuns.length === 0)

  useEffect(() => {
    messagesScrollRef.current?.scrollTo({
      top: messagesScrollRef.current.scrollHeight,
      behavior: 'smooth',
    })
  }, [messages.length, pendingMessage, selectedDialogId])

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
    mutationFn: (id: string) => dialogsApi.deleteDialog({ id, serviceId: activeServiceId }),
    onSuccess: (_data, deletedId) => {
      toast.success('Диалог удалён')
      setConfirmDeleteOpen(false)
      if (selectedDialogId === deletedId) {
        setSelectedDialogId('')
      }
      void queryClient.invalidateQueries({ queryKey: ['dialogs', activeServiceId] })
    },
  })

  const sendMessageMutation = useMutation({
    mutationFn: (payload: { text: string; direction: MessageDirection }) =>
      messagesApi.createMessage({
        createMessageRequest: {
          dialogId: selectedDialogId,
          clientId: payload.direction === 'inbound' ? selectedDialog?.clientIds?.[0] : undefined,
          direction: payload.direction,
          text: payload.text,
        },
      }),
    onMutate: (payload) => {
      setPendingMessage(payload)
      setMsgText('')
    },
    onSuccess: async (_data, payload) => {
      toast.success(
        payload.direction === 'outbound'
          ? 'Ответ сохранён и поставлен в очередь отправки'
          : 'Тестовое входящее сообщение сохранено',
      )
      await queryClient.invalidateQueries({
        queryKey: queryKeys.messages(activeServiceId, selectedDialogId),
      })
      void queryClient.invalidateQueries({ queryKey: ['dialogs', activeServiceId] })
      if (payload.direction === 'inbound') {
        void queryClient.invalidateQueries({ queryKey: ['message-run'] })
        const targetServiceId = activeServiceId
        const targetDialogId = selectedDialogId
        if (refetchTimerRef.current) {
          window.clearTimeout(refetchTimerRef.current)
        }
        refetchTimerRef.current = window.setTimeout(() => {
          void queryClient.invalidateQueries({
            queryKey: queryKeys.messages(targetServiceId, targetDialogId),
          })
          void queryClient.invalidateQueries({
            queryKey: ['message-run'],
          })
        }, 1200)
      }
      setPendingMessage(null)
    },
    onError: (err, payload) => {
      setPendingMessage(null)
      setMsgText(payload.text)
      if (err instanceof ResponseError && err.response.status === 409) {
        void queryClient.invalidateQueries({ queryKey: ['dialogs', activeServiceId] })
      }
    },
  })

  const markProcessedMutation = useMutation({
    mutationFn: (messageId: string) =>
      messagesApi.markMessageProcessed({ messageRequest: { messageId } }),
    onSuccess: () => {
      toast.success('Сообщение отмечено обработанным')
      void queryClient.invalidateQueries({
        queryKey: queryKeys.messages(activeServiceId, selectedDialogId),
      })
    },
  })

  const openCreateModal = () => {
    const defaultClient = focusedClientId || clients[0]?.clientId || ''
    setNewClientId(defaultClient)
    setManualUuidMode(clients.length === 0)
    setCreateOpen(true)
  }

  const handleCreateDialog = (e: FormEvent) => {
    e.preventDefault()
    if (!newClientId.trim() || !activeServiceId) return
    createDialogMutation.mutate()
  }

  const handleSend = (e: FormEvent) => {
    e.preventDefault()
    const trimmed = msgText.trim()
    if (!selectedDialogId || !trimmed || sendMessageMutation.isPending || isSendRestricted) return
    sendMessageMutation.mutate({ text: trimmed, direction })
  }

  if (!activeServiceId) {
    return (
      <div className="p-6">
        <EmptyState
          icon={<MessageSquare className="h-5 w-5" />}
          title="Не выбран активный сервис"
          description="Выберите сервис в сайдбаре, чтобы открыть его диалоги и сообщения."
        />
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
                <p className="mt-0.5 text-xs text-muted">
                  Подробности HTTP-запроса доступны в панели API Debug Log.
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
      <DialogsSidebar
        dialogs={filteredDialogs}
        totalDialogs={dialogs.length}
        isLoading={dialogsQuery.isLoading}
        selectedDialogId={selectedDialogId}
        onSelectDialog={setSelectedDialogId}
        statusFilter={statusFilter}
        onStatusFilterChange={setStatusFilter}
        threadSearch={threadSearch}
        onThreadSearchChange={setThreadSearch}
        focusedClientId={focusedClientId}
        focusedClient={focusedClient}
        onClearFocusedClient={clearFocusedClientId}
        clientMap={clientMap}
        activeRunByDialog={activeRunByDialog}
        canCreateDialog={canUseAdminOperations}
        onOpenCreate={openCreateModal}
      />

      <div className="flex min-w-0 flex-1 flex-col bg-background">
        {selectedDialog ? (
          <>
            <div className="flex items-center justify-between gap-3 border-b border-border bg-sidebar/50 px-5 py-3">
              <div className="min-w-0">
                <div className="flex flex-wrap items-center gap-2">
                  <span className="truncate text-sm font-semibold text-foreground">
                    {primaryClient?.displayName || shortUuid(selectedDialog.id)}
                  </span>
                  <Badge variant={selectedDialog.status === 'active' ? 'analytics' : 'danger'}>
                    {selectedDialog.status === 'active' ? 'Активен' : 'Бот заблокирован'}
                  </Badge>
                  {activeDialogRun && (
                    <button
                      type="button"
                      onClick={() =>
                        openScenarioRun(activeDialogRun.runId, {
                          workflowId: activeDialogRun.workflowId,
                        })
                      }
                      title="Открыть запуск в Сценариях"
                      className="cursor-pointer"
                    >
                      <Badge
                        variant={
                          activeDialogRun.status === 'waiting_payment' ? 'copilot' : 'scenario'
                        }
                        className="hover:opacity-85"
                      >
                        <StatusDot tone="scenario" pulse className="h-1.5 w-1.5" />
                        {activeDialogRun.status === 'waiting_payment'
                          ? 'Ожидает оплату'
                          : 'Ожидает ответ'}
                        {activeDialogRun.blockId ? ` · ${activeDialogRun.blockId}` : ''}
                      </Badge>
                    </button>
                  )}
                  <CopyChip value={selectedDialog.id} />
                </div>
                <p className="mt-0.5 font-mono text-[11px] text-muted">
                  Создан {formatDateTime(selectedDialog.created)}
                  {primaryClient?.phone ? ` · ${primaryClient.phone}` : ''}
                </p>
              </div>

              <div className="flex items-center gap-1.5">
                <Button
                  size="sm"
                  variant="secondary"
                  disabled={!activeService?.ownerId}
                  onClick={() => setStartScenarioOpen(true)}
                >
                  <Play className="h-3.5 w-3.5" />
                  Запустить сценарий
                </Button>
                <Button
                  size="sm"
                  variant="ghost"
                  title="Обновить сообщения и запуски"
                  onClick={() => {
                    void queryClient.invalidateQueries({
                      queryKey: queryKeys.messages(activeServiceId, selectedDialogId),
                    })
                    void queryClient.invalidateQueries({
                      queryKey: ['message-run'],
                    })
                  }}
                >
                  <RefreshCw
                    className={cn(
                      'h-3.5 w-3.5',
                      (messagesQuery.isFetching || runsFetching) && 'animate-spin',
                    )}
                  />
                </Button>
                <Button
                  size="sm"
                  variant={inspectorOpen ? 'secondary' : 'ghost'}
                  title="Показать/скрыть инспектор диалога"
                  onClick={() => setInspectorOpen((v) => !v)}
                >
                  <PanelRight className="h-3.5 w-3.5" />
                </Button>
                <Button
                  size="sm"
                  variant="ghost"
                  title="Удалить диалог"
                  onClick={() => setConfirmDeleteOpen(true)}
                >
                  <Trash2 className="h-3.5 w-3.5 text-domain-danger" />
                </Button>
              </div>
            </div>

            <div ref={messagesScrollRef} className="flex-1 space-y-3 overflow-y-auto p-5">
              {messagesQuery.isLoading && (
                <div className="py-10 text-center text-xs text-muted">Загрузка сообщений…</div>
              )}
              {!messagesQuery.isLoading && messages.length === 0 && !pendingMessage && (
                <div className="py-12 text-center text-xs text-muted">
                  В этом диалоге пока нет сообщений. Отправьте первое сообщение ниже.
                </div>
              )}
              {messages.map((m) => {
                const isOutbound = m.direction === 'outbound'
                const linkedRun = !isOutbound ? messageRunMap.get(m.id) : undefined
                return (
                  <div
                    key={m.id}
                    className={cn('flex flex-col gap-1', isOutbound ? 'items-end' : 'items-start')}
                  >
                    <div
                      className={cn(
                        'max-w-lg whitespace-pre-wrap rounded-xl px-4 py-2.5 text-sm leading-relaxed',
                        isOutbound
                          ? 'bezel-primary bg-inverted text-inverted-foreground'
                          : 'surface-card text-foreground',
                      )}
                    >
                      {m.text}
                    </div>
                    <div className="flex flex-wrap items-center gap-2 px-1 font-mono text-[10px] text-muted">
                      <span>{isOutbound ? 'сервис' : 'клиент'}</span>
                      {m.processingStatus && (
                        <span>· движок: {PROCESSING_LABELS[m.processingStatus]}</span>
                      )}
                      {m.deliveryStatus && (
                        <span
                          className={cn(
                            m.deliveryStatus === 'failed' && 'text-domain-danger',
                            m.deliveryStatus === 'sent' && 'text-domain-analytics',
                          )}
                        >
                          · {DELIVERY_LABELS[m.deliveryStatus]}
                        </span>
                      )}
                      <span className="tabular-nums">{formatTime(m.created)}</span>
                      {linkedRun && (
                        <button
                          type="button"
                          onClick={() =>
                            openScenarioRun(linkedRun.runId, { workflowId: linkedRun.workflowId })
                          }
                          title="Открыть запуск в Сценариях"
                          className="inline-flex items-center gap-1 rounded border border-domain-scenario/30 bg-domain-scenario/10 px-1.5 py-0.5 font-mono text-[10px] text-domain-scenario transition-colors hover:border-domain-scenario/60 cursor-pointer"
                        >
                          <GitBranch className="h-2.5 w-2.5" />
                          · запуск #{shortUuid(linkedRun.runId)} ({linkedRun.status})
                        </button>
                      )}
                      {canUseAdminOperations &&
                        m.direction === 'inbound' &&
                        m.processingStatus !== 'processed' && (
                          <button
                            type="button"
                            onClick={() => markProcessedMutation.mutate(m.id)}
                            className="inline-flex items-center gap-1 rounded border border-border bg-surface px-1.5 py-0.5 text-[10px] text-foreground transition-colors hover:border-border-strong cursor-pointer"
                          >
                            <CheckCircle2 className="h-2.5 w-2.5 text-domain-analytics" />
                            Отметить processed
                          </button>
                        )}
                    </div>
                  </div>
                )
              })}
              {pendingMessage && (
                <div
                  className={cn(
                    'flex flex-col gap-1',
                    pendingMessage.direction === 'outbound' ? 'items-end' : 'items-start',
                  )}
                >
                  <div
                    className={cn(
                      'max-w-lg whitespace-pre-wrap rounded-xl px-4 py-2.5 text-sm leading-relaxed opacity-80',
                      pendingMessage.direction === 'outbound'
                        ? 'bezel-primary bg-inverted text-inverted-foreground'
                        : 'surface-card text-foreground',
                    )}
                  >
                    {pendingMessage.text}
                  </div>
                  <div className="px-1 font-mono text-[10px] text-muted">отправка…</div>
                </div>
              )}
            </div>

            <form
              onSubmit={handleSend}
              className="space-y-2.5 border-t border-border bg-sidebar p-4"
            >
              <div className="flex flex-wrap items-center justify-between gap-2">
                <SegmentedTabs
                  layoutId="dialog-direction"
                  value={direction}
                  onChange={setDirection}
                  options={[
                    { value: 'outbound', label: 'Ответ сервиса (outbound)' },
                    { value: 'inbound', label: 'Тест от клиента (inbound)' },
                  ]}
                />
              </div>
              <div className="flex items-end gap-2">
                <Textarea
                  value={msgText}
                  onChange={(e) => setMsgText(e.target.value)}
                  onKeyDown={(e) => {
                    if (e.key === 'Enter' && !e.shiftKey) {
                      e.preventDefault()
                      const trimmed = msgText.trim()
                      if (trimmed && !sendMessageMutation.isPending && !isSendRestricted) {
                        sendMessageMutation.mutate({ text: trimmed, direction })
                      }
                    }
                  }}
                  placeholder={
                    isSendRestricted && selectedDialog.sendRestriction
                      ? SEND_RESTRICTION_LABELS[selectedDialog.sendRestriction]
                      : direction === 'outbound'
                        ? 'Напишите ответ от имени сервиса…'
                        : 'Симулировать входящую реплику клиента…'
                  }
                  className="min-h-[44px] max-h-32 resize-none py-2.5"
                />
                <Button
                  type="submit"
                  disabled={!msgText.trim() || sendMessageMutation.isPending || isSendRestricted}
                  className="h-[44px] shrink-0"
                >
                  <Send className="h-3.5 w-3.5" />
                  Отправить
                </Button>
              </div>
            </form>
          </>
        ) : (
          <div className="flex flex-1 items-center justify-center p-6 text-xs text-muted">
            Выберите диалог слева{canUseAdminOperations ? ' или создайте новый' : ''}
          </div>
        )}
      </div>

      {selectedDialog && inspectorOpen && (
        <DialogInspector
          dialog={selectedDialog}
          messagesCount={messagesQuery.data?.total ?? messages.length}
          clientMap={clientMap}
          dialogRuns={dialogRuns}
          runsLoading={runsLoading}
          serviceId={activeServiceId}
          ownerId={activeService?.ownerId}
          onOpenScenarioRun={openScenarioRun}
          onStartScenario={() => setStartScenarioOpen(true)}
        />
      )}

      {selectedDialog && (
        <StartDialogScenarioModal
          open={startScenarioOpen}
          onOpenChange={setStartScenarioOpen}
          serviceId={activeServiceId}
          ownerId={activeService?.ownerId}
          dialogId={selectedDialog.id}
          clientId={primaryClientId}
        />
      )}

      <ConfirmDialog
        open={confirmDeleteOpen}
        onOpenChange={setConfirmDeleteOpen}
        title="Удалить диалог?"
        description={`Диалог ${selectedDialog ? shortUuid(selectedDialog.id) : ''} и его история сообщений в этом сервисе будут удалены.`}
        confirmLabel="Удалить диалог"
        pending={deleteDialogMutation.isPending}
        onConfirm={() => {
          if (selectedDialog) deleteDialogMutation.mutate(selectedDialog.id)
        }}
      />

      <CreateDialogModal
        open={createOpen}
        onOpenChange={setCreateOpen}
        serviceName={activeService?.name ?? '—'}
        clients={clients}
        clientId={newClientId}
        onClientIdChange={setNewClientId}
        manualUuidMode={manualUuidMode}
        onToggleManualMode={() => setManualUuidMode((v) => !v)}
        pending={createDialogMutation.isPending}
        onSubmit={handleCreateDialog}
      />
    </div>
  )
}
