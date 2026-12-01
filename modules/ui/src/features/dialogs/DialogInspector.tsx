import { useMutation, useQueryClient } from '@tanstack/react-query'
import { ArrowRight, CheckCircle2, GitBranch, Info, Play, XCircle } from 'lucide-react'
import { useState } from 'react'
import type {
  DialogDto,
  ServiceClientDto,
  WorkflowPaymentStatus,
  WorkflowRunDto,
} from 's1-ui-api'
import {
  Badge,
  Button,
  CopyChip,
  Input,
  JsonViewer,
  SegmentedTabs,
  StatusDot,
} from '@/components/ui'
import { workflowRunsApi } from '@/lib/api'
import { queryKeys } from '@/lib/query-keys'
import { upsertSessionRun } from '@/lib/session-runs'
import { formatDateTime, shortUuid } from '@/lib/utils'
import { toast } from 'sonner'

const RUN_STATUS_META: Record<
  string,
  { label: string; variant: 'scenario' | 'copilot' | 'analytics' | 'danger' }
> = {
  waiting_message: { label: 'Ожидает ответ', variant: 'scenario' },
  waiting_payment: { label: 'Ожидает оплату', variant: 'copilot' },
  completed: { label: 'Завершён', variant: 'analytics' },
  failed: { label: 'Ошибка', variant: 'danger' },
}

function getRunStatusMeta(status: string) {
  return RUN_STATUS_META[status] ?? { label: status, variant: 'scenario' as const }
}

function PaymentEventForm({
  runId,
  pending,
  onSend,
}: {
  runId: string
  pending: boolean
  onSend: (paymentId: string, paymentStatus: WorkflowPaymentStatus) => void
}) {
  const [paymentId, setPaymentId] = useState('')
  const trimmed = paymentId.trim()

  return (
    <div className="space-y-1.5 rounded-lg border border-border bg-subtle/60 p-2">
      <Input
        value={paymentId}
        onChange={(e) => setPaymentId(e.target.value)}
        placeholder="paymentId из платежа…"
        aria-label={`paymentId для запуска ${runId}`}
        className="h-7 font-mono text-[11px]"
      />
      <div className="flex items-center gap-1.5">
        <Button
          type="button"
          size="sm"
          variant="secondary"
          className="flex-1 text-[11px]"
          disabled={!trimmed || pending}
          onClick={() => onSend(trimmed, 'succeeded')}
        >
          <CheckCircle2 className="h-3 w-3 text-domain-analytics" />
          succeeded
        </Button>
        <Button
          type="button"
          size="sm"
          variant="ghost"
          className="text-[11px]"
          disabled={!trimmed || pending}
          onClick={() => onSend(trimmed, 'canceled')}
        >
          <XCircle className="h-3 w-3 text-domain-danger" />
          canceled
        </Button>
      </div>
    </div>
  )
}

export function DialogInspector({
  dialog,
  messagesCount,
  clientMap,
  dialogRuns,
  runsLoading = false,
  serviceId,
  ownerId,
  onOpenScenarioRun,
  onStartScenario,
}: {
  dialog: DialogDto
  messagesCount: number
  clientMap: Map<string, ServiceClientDto>
  dialogRuns: WorkflowRunDto[]
  runsLoading?: boolean
  serviceId: string
  ownerId?: string
  onOpenScenarioRun: (runId: string, opts?: { workflowId?: string }) => void
  onStartScenario: () => void
}) {
  const queryClient = useQueryClient()
  const [tab, setTab] = useState<'details' | 'runs' | 'json'>('details')

  const paymentMutation = useMutation({
    mutationFn: (payload: {
      runId: string
      paymentId: string
      paymentStatus: WorkflowPaymentStatus
    }) =>
      workflowRunsApi.acceptWorkflowRunEvent({
        runId: payload.runId,
        userId: ownerId,
        workflowRunEventRequest: {
          eventId: crypto.randomUUID(),
          paymentId: payload.paymentId,
          paymentStatus: payload.paymentStatus,
        },
      }),
    onSuccess: (updated, payload) => {
      upsertSessionRun(updated, { serviceId, dialogId: dialog.id })
      toast.success(
        payload.paymentStatus === 'succeeded' ? 'Оплата подтверждена' : 'Оплата отменена',
      )
      void queryClient.invalidateQueries({ queryKey: ['message-run'] })
      void queryClient.invalidateQueries({ queryKey: ['workflow-runs', serviceId] })
      void queryClient.invalidateQueries({ queryKey: queryKeys.messages(serviceId, dialog.id) })
      void queryClient.invalidateQueries({ queryKey: ['dialogs', serviceId] })
    },
  })

  const highlightRun =
    dialogRuns.find((r) => r.status === 'waiting_message' || r.status === 'waiting_payment') ??
    dialogRuns[0]

  return (
    <aside className="hidden w-80 shrink-0 flex-col border-l border-border bg-sidebar xl:flex">
      <div className="flex items-center justify-between border-b border-border px-3 py-2.5">
        <SegmentedTabs
          layoutId="dialog-inspector-tab"
          value={tab}
          onChange={setTab}
          className="w-full justify-between"
          options={[
            { value: 'details', label: 'Контекст' },
            { value: 'runs', label: 'Сценарии', badge: dialogRuns.length },
            { value: 'json', label: 'JSON' },
          ]}
        />
      </div>

      <div className="min-h-0 flex-1 space-y-4 overflow-y-auto p-4">
        {tab === 'details' && (
          <>
            <div className="space-y-2">
              <div className="font-mono text-[10px] uppercase tracking-wider text-muted">
                Параметры диалога
              </div>
              <div className="space-y-2.5 rounded-xl border border-border bg-surface p-3.5 text-xs">
                <div className="flex items-center justify-between gap-2">
                  <span className="text-muted">Dialog ID</span>
                  <CopyChip value={dialog.id} />
                </div>
                <div className="flex items-center justify-between gap-2">
                  <span className="text-muted">Тип</span>
                  <span className="font-mono text-foreground">{dialog.type}</span>
                </div>
                <div className="flex items-center justify-between gap-2">
                  <span className="text-muted">Сообщений</span>
                  <span className="font-mono text-foreground tabular-nums">{messagesCount}</span>
                </div>
                <div className="flex items-center justify-between gap-2">
                  <span className="text-muted">Последнее</span>
                  <span className="font-mono text-[11px] text-secondary tabular-nums">
                    {formatDateTime(dialog.lastMessageAt ?? dialog.created)}
                  </span>
                </div>
              </div>
            </div>

            {highlightRun && (() => {
              const highlightMeta = getRunStatusMeta(highlightRun.status)
              return (
                <div className="space-y-2">
                  <div className="font-mono text-[10px] uppercase tracking-wider text-muted">
                    Последний запуск сценария
                  </div>
                  <div className="space-y-2.5 rounded-xl border border-border bg-surface p-3.5 text-xs">
                    <div className="flex items-center justify-between gap-2">
                      <Badge variant={highlightMeta.variant}>
                        {(highlightRun.status === 'waiting_message' ||
                          highlightRun.status === 'waiting_payment') && (
                          <StatusDot tone="scenario" pulse className="h-1.5 w-1.5" />
                        )}
                        {highlightMeta.label}
                      </Badge>
                      <CopyChip value={highlightRun.runId} />
                    </div>
                    {highlightRun.blockId && (
                      <div className="flex items-center justify-between gap-2">
                        <span className="text-muted">Блок</span>
                        <span className="truncate font-mono text-[11px] text-foreground">
                          {highlightRun.blockId}
                        </span>
                      </div>
                    )}
                    <Button
                      type="button"
                      size="sm"
                      variant="secondary"
                      className="w-full justify-between"
                      onClick={() =>
                        onOpenScenarioRun(highlightRun.runId, {
                          workflowId: highlightRun.workflowId,
                        })
                      }
                    >
                      <span>Открыть запуск</span>
                      <ArrowRight className="h-3.5 w-3.5" />
                    </Button>
                  </div>
                </div>
              )
            })()}

            <div className="space-y-2">
              <div className="font-mono text-[10px] uppercase tracking-wider text-muted">
                Участники ({dialog.clientIds.length})
              </div>
              {dialog.clientIds.map((cid) => {
                const c = clientMap.get(cid)
                return (
                  <div
                    key={cid}
                    className="space-y-2 rounded-xl border border-border bg-surface p-3.5 text-xs"
                  >
                    <div className="flex items-center justify-between gap-2">
                      <span className="font-medium text-foreground">
                        {c?.displayName || 'Клиент не в кэше'}
                      </span>
                      {c && (
                        <Badge variant={c.blocked ? 'danger' : 'analytics'}>
                          {c.blocked ? 'Заблокирован' : 'Активен'}
                        </Badge>
                      )}
                    </div>
                    {c?.phone && (
                      <div className="font-mono text-[11px] text-secondary tabular-nums">
                        {c.phone}
                      </div>
                    )}
                    {c?.email && <div className="font-mono text-[11px] text-muted">{c.email}</div>}
                    <CopyChip value={cid} full />
                  </div>
                )
              })}
            </div>
          </>
        )}

        {tab === 'runs' && (
          <div className="space-y-3">
            <div className="flex items-center justify-between gap-2">
              <div className="font-mono text-[10px] uppercase tracking-wider text-muted">
                Запуски ({dialogRuns.length})
              </div>
              <Button type="button" size="sm" variant="secondary" onClick={onStartScenario}>
                <Play className="h-3 w-3" />
                Запустить сценарий
              </Button>
            </div>

            <div className="flex items-start gap-2 rounded-xl border border-border bg-subtle/70 p-3 text-[11px] leading-relaxed text-secondary">
              <Info className="mt-0.5 h-3.5 w-3.5 shrink-0 text-muted" />
              <p>
                Тут будет полный список запусков диалога — в{' '}
                <code className="font-mono text-foreground">s1-workflow-engine</code> пока нет
                метода list. Ниже показаны запуски, найденные по входящим сообщениям (
                <code className="font-mono text-foreground">by-message</code>) или стартованные в
                этой сессии.
              </p>
            </div>

            {runsLoading ? (
              <div className="py-6 text-center text-xs text-muted">Загрузка запусков…</div>
            ) : dialogRuns.length === 0 ? (
              <div className="space-y-2 rounded-xl border border-border bg-surface p-4 text-center text-xs text-muted">
                <GitBranch className="mx-auto h-4 w-4 text-muted" />
                <p>С этим диалогом ещё не связано ни одного запуска сценария.</p>
              </div>
            ) : (
              <div className="space-y-2.5">
                {dialogRuns.map((run) => {
                  const statusMeta = getRunStatusMeta(run.status)
                  return (
                    <div
                      key={run.runId}
                      className="space-y-2.5 rounded-xl border border-border bg-surface p-3.5 text-xs"
                    >
                      <div className="flex items-center justify-between gap-2">
                        <Badge variant={statusMeta.variant}>
                          {(run.status === 'waiting_message' ||
                            run.status === 'waiting_payment') && (
                            <StatusDot tone="scenario" pulse className="h-1.5 w-1.5" />
                          )}
                          {statusMeta.label}
                        </Badge>
                        <CopyChip value={run.runId} />
                      </div>

                      <div className="space-y-1.5 text-[11px]">
                        <div className="flex items-center justify-between gap-2">
                          <span className="text-muted">Воркфлоу</span>
                          <span className="truncate font-mono text-foreground">
                            {shortUuid(run.workflowId)}
                          </span>
                        </div>
                        {run.blockId && (
                          <div className="flex items-center justify-between gap-2">
                            <span className="text-muted">Текущий блок</span>
                            <span className="truncate font-mono text-foreground">
                              {run.blockId}
                            </span>
                          </div>
                        )}
                      </div>

                      {run.error && (
                        <div className="rounded-lg border border-domain-danger/25 bg-domain-danger/10 px-2.5 py-1.5 font-mono text-[10px] text-domain-danger">
                          {run.error}
                        </div>
                      )}

                      {run.status === 'waiting_payment' && (
                        <PaymentEventForm
                          runId={run.runId}
                          pending={paymentMutation.isPending}
                          onSend={(paymentId, paymentStatus) =>
                            paymentMutation.mutate({
                              runId: run.runId,
                              paymentId,
                              paymentStatus,
                            })
                          }
                        />
                      )}

                      <Button
                        type="button"
                        size="sm"
                        variant="ghost"
                        className="w-full justify-between"
                        onClick={() =>
                          onOpenScenarioRun(run.runId, { workflowId: run.workflowId })
                        }
                      >
                        <span>Открыть в Сценариях</span>
                        <ArrowRight className="h-3.5 w-3.5" />
                      </Button>
                    </div>
                  )
                })}
              </div>
            )}
          </div>
        )}

        {tab === 'json' && (
          <JsonViewer data={dialog} title="DialogDto" maxHeightClass="max-h-[75vh]" />
        )}
      </div>
    </aside>
  )
}
