import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  AlertTriangle,
  ArrowRight,
  CheckCircle2,
  CreditCard,
  MessageSquare,
  RefreshCw,
  Send,
  X,
  XCircle,
} from 'lucide-react'
import { useEffect, useMemo, useState, type FormEvent } from 'react'
import type {
  ServiceClientDto,
  WorkflowPaymentStatus,
  WorkflowRunDto,
} from 's1-ui-api'
import { toast } from 'sonner'
import {
  Badge,
  Button,
  CopyChip,
  Input,
  JsonViewer,
  Label,
  MermaidDiagram,
  SegmentedTabs,
  SlideOverDrawer,
  StatusDot,
  type BadgeProps,
  type MermaidDirection,
} from '@/components/ui'
import { extractApiError, workflowBlocksApi, workflowRunsApi } from '@/lib/api'
import { useAppState } from '@/lib/app-state'
import { queryKeys } from '@/lib/query-keys'
import { upsertSessionRun, useSessionRuns } from '@/lib/session-runs'
import { cn, formatDateTime, shortUuid } from '@/lib/utils'
import { orderWorkflowBlocks, parseBlockMetadata } from './demo-workflows'
import { buildWorkflowMermaid } from './mermaid-builders'

export type WorkflowRunStatus =
  | 'waiting_message'
  | 'waiting_payment'
  | 'waiting_http'
  | 'completed'
  | 'failed'

export const RUN_STATUS_META: Record<
  WorkflowRunStatus,
  {
    label: string
    variant: BadgeProps['variant']
    dotTone: 'copilot' | 'scenario' | 'analytics' | 'danger'
    pulse: boolean
  }
> = {
  waiting_message: {
    label: 'Ждёт сообщение',
    variant: 'copilot',
    dotTone: 'copilot',
    pulse: true,
  },
  waiting_payment: {
    label: 'Ждёт оплату',
    variant: 'scenario',
    dotTone: 'scenario',
    pulse: true,
  },
  waiting_http: {
    label: 'Ждёт внешний сервис',
    variant: 'scenario',
    dotTone: 'scenario',
    pulse: true,
  },
  completed: {
    label: 'Завершён',
    variant: 'analytics',
    dotTone: 'analytics',
    pulse: false,
  },
  failed: {
    label: 'Ошибка',
    variant: 'danger',
    dotTone: 'danger',
    pulse: false,
  },
}

export function RunStatusBadge({ status }: { status: string }) {
  const meta = RUN_STATUS_META[status as WorkflowRunStatus]
  if (!meta) {
    return <Badge variant="default">{status}</Badge>
  }
  return (
    <Badge variant={meta.variant} className="gap-1.5">
      <StatusDot tone={meta.dotTone} pulse={meta.pulse} />
      <span>{meta.label}</span>
    </Badge>
  )
}

export function RunInspectorDrawer({
  open,
  onOpenChange,
  runId,
  initialRun,
  serviceId,
  userId,
  clientMap,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  runId: string | null
  initialRun?: WorkflowRunDto
  serviceId: string
  userId?: string
  clientMap: Map<string, ServiceClientDto>
}) {
  const queryClient = useQueryClient()
  const { openDialogById } = useAppState()

  const sessionRuns = useSessionRuns()

  const [tab, setTab] = useState<'state' | 'json'>('state')
  const [messageText, setMessageText] = useState('')
  const [paymentIdInput, setPaymentIdInput] = useState('')
  const [eventError, setEventError] = useState<string | null>(null)
  const [diagramDirection, setDiagramDirection] = useState<MermaidDirection>('TD')
  const [inspectedBlockId, setInspectedBlockId] = useState<string | null>(null)

  const runQuery = useQuery({
    queryKey: queryKeys.workflowRun(runId ?? '', userId),
    enabled: open && Boolean(runId),
    initialData: initialRun,
    refetchInterval: (query) => (query.state.data?.status === 'waiting_http' ? 2000 : false),
    queryFn: async () => {
      const fetched = await workflowRunsApi.getWorkflowRun({
        runId: runId!,
        userId,
      })
      upsertSessionRun(fetched, { serviceId })
      return fetched
    },
  })

  const run = runQuery.data ?? initialRun

  const sessionEntry = useMemo(
    () => (runId ? sessionRuns.find((entry) => entry.run.runId === runId) : undefined),
    [sessionRuns, runId],
  )
  const entryBlockId = sessionEntry?.entryBlockId
  const dialogId = sessionEntry?.dialogId
  const clientId = sessionEntry?.clientId
  const messageIds = sessionEntry?.messageIds
  const runServiceId = sessionEntry?.serviceId ?? serviceId

  const blocksQuery = useQuery({
    queryKey: queryKeys.workflowBlocks(run?.workflowId ?? '', userId),
    enabled: open && Boolean(run?.workflowId),
    staleTime: 15_000,
    queryFn: () =>
      workflowBlocksApi.listWorkflowBlocks({
        workflowId: run!.workflowId,
        userId,
      }),
  })

  const orderedBlocks = useMemo(
    () => orderWorkflowBlocks(blocksQuery.data?.blocks ?? []),
    [blocksQuery.data?.blocks],
  )

  const mermaid = useMemo(
    () =>
      buildWorkflowMermaid({
        blocks: blocksQuery.data?.blocks ?? [],
        direction: diagramDirection,
        selectedBlockId: inspectedBlockId,
        activeBlockId: run?.blockId,
        activeStatus: run?.status,
      }),
    [blocksQuery.data?.blocks, diagramDirection, inspectedBlockId, run?.blockId, run?.status],
  )

  const inspectedBlock = useMemo(
    () => orderedBlocks.find((b) => b.id === inspectedBlockId) ?? null,
    [orderedBlocks, inspectedBlockId],
  )

  const inspectedMeta = useMemo(
    () => (inspectedBlock ? parseBlockMetadata(inspectedBlock.metadata) : null),
    [inspectedBlock],
  )

  useEffect(() => {
    if (!open) return
    setTab('state')
    setEventError(null)
    setMessageText('')
    setPaymentIdInput('')
    setInspectedBlockId(null)
  }, [open, runId])

  const sendEventMutation = useMutation({
    mutationFn: async (
      payload:
        | { kind: 'text'; text: string }
        | { kind: 'payment'; paymentId: string; paymentStatus: WorkflowPaymentStatus },
    ) => {
      if (!run) throw new Error('Запуск не загружен')
      const eventId = crypto.randomUUID()
      return workflowRunsApi.acceptWorkflowRunEvent({
        runId: run.runId,
        userId,
        workflowRunEventRequest:
          payload.kind === 'text'
            ? { eventId, text: payload.text }
            : { eventId, paymentId: payload.paymentId, paymentStatus: payload.paymentStatus },
      })
    },
    onSuccess: (updated) => {
      setEventError(null)
      setMessageText('')
      upsertSessionRun(updated, { serviceId })
      queryClient.setQueryData(queryKeys.workflowRun(updated.runId, userId), updated)
      void queryClient.invalidateQueries({ queryKey: ['workflow-runs', serviceId] })
      const statusLabel = RUN_STATUS_META[updated.status as WorkflowRunStatus]?.label ?? updated.status
      toast.success(`Событие принято · статус: ${statusLabel}`)
    },
    onError: async (err) => {
      const msg = await extractApiError(err)
      setEventError(msg)
    },
  })

  const handleSendText = (e: FormEvent) => {
    e.preventDefault()
    const trimmed = messageText.trim()
    if (!trimmed) return
    setEventError(null)
    sendEventMutation.mutate({ kind: 'text', text: trimmed })
  }

  const handleSendPayment = (paymentStatus: WorkflowPaymentStatus) => {
    const pid = paymentIdInput.trim()
    if (!pid) {
      setEventError('Укажите paymentId для подтверждения или отмены платежа.')
      return
    }
    setEventError(null)
    sendEventMutation.mutate({ kind: 'payment', paymentId: pid, paymentStatus })
  }

  const linkedClient = clientId ? clientMap.get(clientId) : undefined

  return (
    <SlideOverDrawer
      open={open}
      onOpenChange={onOpenChange}
      title={run ? `Запуск ${shortUuid(run.runId)}` : 'Инспектор запуска'}
      subtitle={entryBlockId ? `entry: ${entryBlockId}` : runId ?? undefined}
      badge={run ? <RunStatusBadge status={run.status} /> : undefined}
      headerExtra={
        <div className="flex items-center justify-between gap-2">
          <SegmentedTabs
            layoutId="run-inspector-tabs"
            value={tab}
            onChange={setTab}
            options={[
              { value: 'state', label: 'Состояние' },
              { value: 'json', label: 'JSON' },
            ]}
          />
          {runId && (
            <Button
              size="sm"
              variant="ghost"
              onClick={() => void runQuery.refetch()}
              disabled={runQuery.isFetching}
              title="Обновить состояние запуска"
            >
              <RefreshCw className={cn('h-3.5 w-3.5', runQuery.isFetching && 'animate-spin')} />
            </Button>
          )}
        </div>
      }
    >
      {!run ? (
        <div className="py-12 text-center text-xs text-muted">
          {runQuery.isLoading ? 'Загрузка состояния запуска…' : 'Данные запуска недоступны.'}
        </div>
      ) : tab === 'json' ? (
        <JsonViewer data={run} title="WorkflowRunDto" maxHeightClass="max-h-[78vh]" />
      ) : (
        <div className="space-y-5">
          {run.status === 'failed' && (
            <div className="flex items-start gap-2.5 rounded-xl border border-domain-danger/35 bg-domain-danger/8 p-3.5 text-xs">
              <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0 text-domain-danger" />
              <div className="min-w-0">
                <div className="font-semibold text-domain-danger">Выполнение остановлено с ошибкой</div>
                <p className="mt-1 break-words font-mono text-[11px] text-foreground">
                  {run.error || 'Причина ошибки не указана'}
                </p>
              </div>
            </div>
          )}

          <div className="space-y-2">
            <div className="font-mono text-[10px] uppercase tracking-wider text-muted">
              Параметры запуска
            </div>
            <div className="space-y-2.5 rounded-xl border border-border bg-subtle/40 p-3.5 text-xs">
              <div className="flex items-center justify-between gap-2">
                <span className="text-muted">runId</span>
                <CopyChip value={run.runId} />
              </div>
              <div className="flex items-center justify-between gap-2">
                <span className="text-muted">workflowId</span>
                <CopyChip value={run.workflowId} />
              </div>
              <div className="flex items-center justify-between gap-2">
                <span className="text-muted">entryBlockId</span>
                <span className="font-mono text-foreground">{entryBlockId ?? '—'}</span>
              </div>
              <div className="flex items-center justify-between gap-2">
                <span className="text-muted">Текущий blockId</span>
                <span className="font-mono text-foreground">{run.blockId ?? '—'}</span>
              </div>
              {sessionEntry?.recordedAt && (
                <div className="flex items-center justify-between gap-2">
                  <span className="text-muted">В сессии с</span>
                  <span className="font-mono text-[11px] text-secondary tabular-nums">
                    {formatDateTime(sessionEntry.recordedAt)}
                  </span>
                </div>
              )}
            </div>
          </div>

          <div className="space-y-2">
            <div className="flex items-center justify-between">
              <span className="font-mono text-[10px] uppercase tracking-wider text-muted">
                Карта блоков сценария ({orderedBlocks.length})
              </span>
              {run.blockId && (
                <span className="font-mono text-[10px] text-domain-scenario">
                  активен: {run.blockId}
                </span>
              )}
            </div>
            {blocksQuery.isLoading ? (
              <div className="h-[220px] animate-pulse rounded-xl border border-border bg-subtle/50" />
            ) : orderedBlocks.length === 0 ? (
              <div className="rounded-xl border border-border bg-subtle/40 px-3 py-2.5 text-xs text-muted">
                Блоки сценария недоступны (возможно, сценарий был удалён).
              </div>
            ) : (
              <div className="space-y-2.5">
                <MermaidDiagram
                  compact
                  code={mermaid.code}
                  direction={diagramDirection}
                  onDirectionChange={setDiagramDirection}
                  onNodeClick={(nodeId) => {
                    const clicked = mermaid.nodeMap.get(nodeId)
                    if (clicked) {
                      setInspectedBlockId((prev) => (prev === clicked.id ? null : clicked.id))
                    }
                  }}
                  minHeightClass="min-h-[220px]"
                  maxHeightClass="max-h-[320px]"
                />

                {inspectedBlock && (
                  <div className="space-y-2 rounded-xl border border-border bg-surface p-3 text-xs">
                    <div className="flex items-center justify-between gap-2">
                      <div className="flex flex-wrap items-center gap-1.5">
                        <CopyChip value={inspectedBlock.id} full />
                        <Badge variant="default" className="font-mono text-[10px]">
                          {inspectedBlock.type}
                        </Badge>
                        {inspectedBlock.id === run.blockId && (
                          <Badge
                            variant={run.status === 'failed' ? 'danger' : 'copilot'}
                            className="font-mono text-[10px]"
                          >
                            активен
                          </Badge>
                        )}
                      </div>
                      <button
                        type="button"
                        onClick={() => setInspectedBlockId(null)}
                        className="rounded p-1 text-muted transition-colors hover:bg-elevated hover:text-foreground cursor-pointer"
                        title="Скрыть детали блока"
                      >
                        <X className="h-3.5 w-3.5" />
                      </button>
                    </div>
                    <JsonViewer
                      data={inspectedMeta?.parsed ?? inspectedBlock.metadata}
                      title={`metadata · ${inspectedBlock.id}`}
                      maxHeightClass="max-h-36"
                    />
                  </div>
                )}
              </div>
            )}
          </div>

          {dialogId && (
            <div className="space-y-2">
              <div className="font-mono text-[10px] uppercase tracking-wider text-muted">
                Связанный диалог
              </div>
              <div className="space-y-3 rounded-xl border border-border bg-subtle/40 p-3.5 text-xs">
                <div className="flex items-center justify-between gap-2">
                  <div>
                    <div className="font-medium text-foreground">
                      {linkedClient?.displayName ||
                        (clientId ? shortUuid(clientId) : 'Клиент')}
                    </div>
                    {linkedClient?.phone && (
                      <div className="font-mono text-[11px] text-muted">{linkedClient.phone}</div>
                    )}
                  </div>
                  <Button
                    size="sm"
                    variant="outline"
                    onClick={() => openDialogById(dialogId, runServiceId)}
                  >
                    <MessageSquare className="h-3.5 w-3.5" />
                    Открыть диалог
                    <ArrowRight className="h-3.5 w-3.5" />
                  </Button>
                </div>

                <div className="flex items-center justify-between gap-2">
                  <span className="text-muted">dialogId</span>
                  <CopyChip value={dialogId} />
                </div>

                <div className="space-y-1.5 border-t border-border pt-2.5">
                  <div className="flex items-center justify-between">
                    <span className="text-muted">Сообщения сессии (messageIds)</span>
                    <Badge variant="default" className="font-mono text-[10px] tabular-nums">
                      {messageIds?.length ?? 0}
                    </Badge>
                  </div>
                  {messageIds && messageIds.length > 0 && (
                    <div className="flex flex-wrap gap-1.5 pt-1">
                      {messageIds.map((mid) => (
                        <CopyChip key={mid} value={mid} />
                      ))}
                    </div>
                  )}
                </div>
              </div>
            </div>
          )}

          {(run.status === 'waiting_message' || run.status === 'waiting_payment') && (
            <div className="space-y-2">
              <div className="font-mono text-[10px] uppercase tracking-wider text-muted">
                Симулятор событий
              </div>

              {run.status === 'waiting_message' && !dialogId && (
                <form
                  onSubmit={handleSendText}
                  className="space-y-3 rounded-xl border border-domain-ui/30 bg-domain-ui/6 p-3.5"
                >
                  <div className="text-xs text-secondary">
                    Автономный запуск ждёт текст на блоке{' '}
                    <code className="font-mono text-foreground">{run.blockId}</code>.
                  </div>
                  <div className="space-y-1.5">
                    <Label htmlFor="sim-event-text">Текст сообщения</Label>
                    <div className="flex gap-2">
                      <Input
                        id="sim-event-text"
                        value={messageText}
                        onChange={(e) => setMessageText(e.target.value)}
                        placeholder="Введите текст для продолжения…"
                        disabled={sendEventMutation.isPending}
                      />
                      <Button
                        type="submit"
                        disabled={!messageText.trim() || sendEventMutation.isPending}
                      >
                        <Send className="h-3.5 w-3.5" />
                        Отправить текст
                      </Button>
                    </div>
                  </div>
                </form>
              )}

              {run.status === 'waiting_message' && dialogId && (
                <div className="space-y-3 rounded-xl border border-domain-ui/30 bg-domain-ui/6 p-3.5 text-xs">
                  <p className="leading-relaxed text-secondary">
                    Запуск связан с личным диалогом. Входящие ответы клиента для продолжения
                    сценария поступают через <code className="font-mono text-foreground">s1-dialogs</code>{' '}
                    (отправьте inbound-сообщение в диалоге).
                  </p>
                  <Button
                    size="sm"
                    variant="outline"
                    onClick={() => openDialogById(dialogId, runServiceId)}
                  >
                    <MessageSquare className="h-3.5 w-3.5" />
                    Перейти в диалог
                    <ArrowRight className="h-3.5 w-3.5" />
                  </Button>
                </div>
              )}

              {run.status === 'waiting_payment' && (
                <div className="space-y-3 rounded-xl border border-domain-scenario/35 bg-domain-scenario/8 p-3.5">
                  <div className="flex items-center gap-2 text-xs font-medium text-foreground">
                    <CreditCard className="h-4 w-4 text-domain-scenario" />
                    <span>Ожидание результата платежа</span>
                  </div>
                  <div className="space-y-1.5">
                    <Label htmlFor="sim-payment-id">paymentId</Label>
                    <Input
                      id="sim-payment-id"
                      value={paymentIdInput}
                      onChange={(e) => setPaymentIdInput(e.target.value)}
                      placeholder="Идентификатор платежа"
                      className="font-mono text-xs"
                      disabled={sendEventMutation.isPending}
                    />
                  </div>
                  <div className="flex flex-wrap gap-2">
                    <Button
                      type="button"
                      size="sm"
                      variant="primary"
                      disabled={!paymentIdInput.trim() || sendEventMutation.isPending}
                      onClick={() => handleSendPayment('succeeded')}
                    >
                      <CheckCircle2 className="h-3.5 w-3.5" />
                      Подтвердить оплату (succeeded)
                    </Button>
                    <Button
                      type="button"
                      size="sm"
                      variant="danger"
                      disabled={!paymentIdInput.trim() || sendEventMutation.isPending}
                      onClick={() => handleSendPayment('canceled')}
                    >
                      <XCircle className="h-3.5 w-3.5" />
                      Отменить оплату (canceled)
                    </Button>
                  </div>
                </div>
              )}

              {eventError && (
                <div className="flex items-start gap-2 rounded-xl border border-domain-danger/35 bg-domain-danger/8 p-3 text-xs text-domain-danger">
                  <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0" />
                  <span className="break-words">{eventError}</span>
                </div>
              )}
            </div>
          )}
        </div>
      )}
    </SlideOverDrawer>
  )
}
