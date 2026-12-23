import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { AlertTriangle, Bot, MessageSquare, Play } from 'lucide-react'
import { useEffect, useMemo, useState, type FormEvent } from 'react'
import type { ServiceClientDto, WorkflowBlockDto, WorkflowRunDto } from 's1-ui-api'
import { toast } from 'sonner'
import { Badge, Button, Label, Modal } from '@/components/ui'
import { clientsApi, dialogsApi, extractApiError, workflowRunsApi } from '@/lib/api'
import { TestPaymentOption } from '@/features/scenarios/TestPaymentOption'
import { queryKeys } from '@/lib/query-keys'
import { upsertSessionRun } from '@/lib/session-runs'
import { cn, shortUuid } from '@/lib/utils'
import {
  isEntryBlock,
  parseBlockMetadata,
} from './demo-workflows'

type RunLinkMode = 'standalone' | 'dialog'

export function StartRunModal({
  open,
  onOpenChange,
  serviceId,
  userId,
  workflowId,
  blocks,
  initialEntryBlockId,
  onStarted,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  serviceId: string
  userId?: string
  workflowId: string
  blocks: WorkflowBlockDto[]
  initialEntryBlockId?: string
  onStarted: (run: WorkflowRunDto) => void
}) {
  const queryClient = useQueryClient()

  const entryCandidates = useMemo(() => {
    const strict = blocks.filter(isEntryBlock)
    return strict.length > 0 ? strict : blocks
  }, [blocks])

  const [entryBlockId, setEntryBlockId] = useState('')
  const [linkMode, setLinkMode] = useState<RunLinkMode>('standalone')
  const [selectedDialogId, setSelectedDialogId] = useState('')
  const [testPayments, setTestPayments] = useState(false)
  useEffect(() => setTestPayments(false), [open, serviceId, workflowId])
  const [submitError, setSubmitError] = useState<string | null>(null)

  const dialogsQuery = useQuery({
    queryKey: queryKeys.dialogs(serviceId),
    enabled: open && Boolean(serviceId),
    queryFn: () =>
      dialogsApi.listDialogs({
        serviceId,
        page: 0,
        size: 100,
      }),
  })

  const clientsQuery = useQuery({
    queryKey: queryKeys.clients(serviceId),
    enabled: open && Boolean(serviceId),
    staleTime: 30_000,
    queryFn: () =>
      clientsApi.listClients({
        serviceId,
        page: 0,
        size: 100,
      }),
  })

  const privateDialogs = useMemo(
    () =>
      (dialogsQuery.data?.items ?? []).filter(
        (d) => d.type === 'private' && d.clientIds && d.clientIds.length > 0,
      ),
    [dialogsQuery.data?.items],
  )

  const clientMap = useMemo(
    () =>
      new Map<string, ServiceClientDto>(
        (clientsQuery.data?.items ?? []).map((c) => [c.clientId, c]),
      ),
    [clientsQuery.data?.items],
  )

  useEffect(() => {
    if (!open) return
    setSubmitError(null)
    if (initialEntryBlockId && entryCandidates.some((b) => b.id === initialEntryBlockId)) {
      setEntryBlockId(initialEntryBlockId)
    } else if (entryCandidates.length > 0) {
      setEntryBlockId(entryCandidates[0].id)
    } else {
      setEntryBlockId('')
    }
  }, [open, initialEntryBlockId, entryCandidates])

  useEffect(() => {
    if (!open) return
    if (privateDialogs.length > 0 && !privateDialogs.some((d) => d.id === selectedDialogId)) {
      setSelectedDialogId(privateDialogs[0].id)
    } else if (privateDialogs.length === 0) {
      setSelectedDialogId('')
    }
  }, [open, privateDialogs, selectedDialogId])

  const selectedDialog = privateDialogs.find((d) => d.id === selectedDialogId)
  const selectedClientId = selectedDialog?.clientIds?.[0]
  const selectedClient = selectedClientId ? clientMap.get(selectedClientId) : undefined

  const startMutation = useMutation({
    mutationFn: async () => {
      const runId = crypto.randomUUID()
      const useDialog = linkMode === 'dialog' && selectedDialog && selectedClientId
      const dialogId = useDialog ? selectedDialog.id : undefined
      const clientId = useDialog ? selectedClientId : undefined
      const request = {
        userId,
        startWorkflowRunRequest: {
          runId,
          workflowId,
          entryBlockId,
          dialogId,
          clientId,
        },
      }
      const created = testPayments
        ? await workflowRunsApi.startWorkflowTestRun(request)
        : await workflowRunsApi.startWorkflowRun(request)
      return { created, entryBlockId, dialogId, clientId }
    },
    onSuccess: ({ created, entryBlockId: startedEntryBlockId, dialogId, clientId }) => {
      setSubmitError(null)
      upsertSessionRun(created, {
        serviceId,
        entryBlockId: startedEntryBlockId,
        dialogId,
        clientId,
      })
      void queryClient.invalidateQueries({ queryKey: ['workflow-runs', serviceId] })
      toast.success(`Запуск ${shortUuid(created.runId)} создан`)
      onOpenChange(false)
      onStarted(created)
    },
    onError: async (err) => {
      const msg = await extractApiError(err)
      setSubmitError(msg)
    },
  })

  const canSubmit =
    Boolean(entryBlockId) &&
    (linkMode === 'standalone' || Boolean(selectedDialog && selectedClientId)) &&
    !startMutation.isPending

  const handleSubmit = (e: FormEvent) => {
    e.preventDefault()
    if (!canSubmit) return
    setSubmitError(null)
    startMutation.mutate()
  }

  return (
    <Modal
      open={open}
      onOpenChange={onOpenChange}
      title="Запустить сценарий"
      description={`Воркфлоу ${shortUuid(workflowId)}`}
      className="max-w-lg"
    >
      <form onSubmit={handleSubmit} className="space-y-4">
        <div className="space-y-1.5">
          <Label htmlFor="start-run-entry">Входной блок (entryBlockId)</Label>
          {entryCandidates.length > 0 ? (
            <select
              id="start-run-entry"
              value={entryBlockId}
              onChange={(e) => setEntryBlockId(e.target.value)}
              className="flex h-9 w-full rounded-lg border border-border-strong bg-background px-3 font-mono text-xs text-foreground focus:outline-none"
            >
              {entryCandidates.map((b) => {
                const { parsed } = parseBlockMetadata(b.metadata)
                const cmd = typeof parsed?.command === 'string' ? ` (${parsed.command})` : ''
                return (
                  <option key={b.id} value={b.id}>
                    {b.id} · {b.type}
                    {cmd}
                  </option>
                )
              })}
            </select>
          ) : (
            <div className="rounded-xl border border-domain-danger/25 bg-domain-danger/8 p-3 text-xs text-domain-danger">
              В этом сценарии нет входных блоков (<code className="font-mono">scope=entry</code>).
            </div>
          )}
        </div>

        <div className="space-y-2">
          <Label>Режим выполнения</Label>
          <div className="grid grid-cols-2 gap-2">
            <button
              type="button"
              onClick={() => setLinkMode('standalone')}
              className={cn(
                'flex items-start gap-2.5 rounded-xl border p-3 text-left transition-colors cursor-pointer',
                linkMode === 'standalone'
                  ? 'border-domain-scenario/50 bg-domain-scenario/10'
                  : 'border-border bg-subtle/60 hover:border-border-strong',
              )}
            >
              <Bot className="mt-0.5 h-4 w-4 shrink-0 text-domain-scenario" />
              <div>
                <div className="text-xs font-semibold text-foreground">Автономный запуск</div>
                <div className="mt-0.5 text-[11px] text-muted">
                  События отправляются вручную через инспектор
                </div>
              </div>
            </button>

            <button
              type="button"
              onClick={() => setLinkMode('dialog')}
              className={cn(
                'flex items-start gap-2.5 rounded-xl border p-3 text-left transition-colors cursor-pointer',
                linkMode === 'dialog'
                  ? 'border-domain-ui/50 bg-domain-ui/10'
                  : 'border-border bg-subtle/60 hover:border-border-strong',
              )}
            >
              <MessageSquare className="mt-0.5 h-4 w-4 shrink-0 text-domain-ui" />
              <div>
                <div className="text-xs font-semibold text-foreground">Связать с диалогом</div>
                <div className="mt-0.5 text-[11px] text-muted">
                  Ответы идут в личный диалог s1-dialogs
                </div>
              </div>
            </button>
          </div>
        </div>

        {linkMode === 'dialog' && (
          <div className="space-y-2.5 rounded-xl border border-border bg-subtle/50 p-3.5">
            <div className="flex items-center justify-between">
              <Label htmlFor="start-run-dialog">Личный диалог</Label>
              <Badge variant="default" className="font-mono text-[10px]">
                private · {privateDialogs.length}
              </Badge>
            </div>

            {dialogsQuery.isLoading ? (
              <div className="py-2 text-xs text-muted">Загрузка диалогов…</div>
            ) : privateDialogs.length > 0 ? (
              <>
                <select
                  id="start-run-dialog"
                  value={selectedDialogId}
                  onChange={(e) => setSelectedDialogId(e.target.value)}
                  className="flex h-9 w-full rounded-lg border border-border-strong bg-background px-3 text-xs text-foreground focus:outline-none"
                >
                  {privateDialogs.map((d) => {
                    const cid = d.clientIds[0]
                    const client = cid ? clientMap.get(cid) : undefined
                    const label = client?.displayName || shortUuid(cid)
                    return (
                      <option key={d.id} value={d.id}>
                        {label} · диалог {shortUuid(d.id)} ({d.status})
                      </option>
                    )
                  })}
                </select>
                {selectedDialog && selectedClientId && (
                  <div className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-border bg-surface px-3 py-2 text-[11px]">
                    <span className="text-muted">Клиент:</span>
                    <span className="font-medium text-foreground">
                      {selectedClient?.displayName || shortUuid(selectedClientId)}
                      {selectedClient?.phone ? ` (${selectedClient.phone})` : ''}
                    </span>
                  </div>
                )}
              </>
            ) : (
              <p className="text-xs leading-relaxed text-muted">
                У сервиса пока нет личных диалогов с участниками. Создайте диалог во вкладке
                «Диалоги» или запустите сценарий в автономном режиме.
              </p>
            )}
          </div>
        )}

        {open && (testPayments || blocks.some(block => block.type === 'create_invoice')) && (
          <TestPaymentOption serviceId={serviceId} checked={testPayments} onChange={setTestPayments} disabled={startMutation.isPending} />
        )}

        {submitError && (
          <div className="flex items-start gap-2 rounded-xl border border-domain-danger/35 bg-domain-danger/8 p-3 text-xs text-domain-danger">
            <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0" />
            <span className="break-words">{submitError}</span>
          </div>
        )}

        <div className="flex justify-end gap-2 pt-2">
          <Button type="button" variant="ghost" onClick={() => onOpenChange(false)}>
            Отмена
          </Button>
          <Button type="submit" disabled={!canSubmit}>
            <Play className="h-3.5 w-3.5" />
            {startMutation.isPending ? 'Запуск…' : testPayments ? 'Запустить с тестовой кассой' : 'Запустить'}
          </Button>
        </div>
      </form>
    </Modal>
  )
}
