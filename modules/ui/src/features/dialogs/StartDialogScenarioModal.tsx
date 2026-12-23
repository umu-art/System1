import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Play } from 'lucide-react'
import { useEffect, useMemo, useState, type FormEvent } from 'react'
import type { WorkflowBlockDto, WorkflowRunDto } from 's1-ui-api'
import { Button, Label, Modal } from '@/components/ui'
import { extractApiError, workflowBlocksApi, workflowRunsApi, workflowsApi } from '@/lib/api'
import { TestPaymentOption } from '@/features/scenarios/TestPaymentOption'
import { queryKeys } from '@/lib/query-keys'
import { upsertSessionRun } from '@/lib/session-runs'
import { shortUuid } from '@/lib/utils'
import { isEntryBlock, parseBlockMetadata } from '@/features/scenarios/demo-workflows'
import { toast } from 'sonner'

interface EntryBlockOption {
  id: string
  label: string
}

function parseEntryBlock(block: WorkflowBlockDto): EntryBlockOption {
  const { parsed } = parseBlockMetadata(block.metadata)
  const cmd = typeof parsed?.command === 'string' && parsed.command ? parsed.command : block.type
  return { id: block.id, label: `${cmd} · ${block.id}` }
}

export function StartDialogScenarioModal({
  open,
  onOpenChange,
  serviceId,
  ownerId,
  dialogId,
  clientId,
  onStarted,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  serviceId: string
  ownerId?: string
  dialogId: string
  clientId?: string
  onStarted?: (run: WorkflowRunDto) => void
}) {
  const queryClient = useQueryClient()
  const [workflowId, setWorkflowId] = useState('')
  const [entryBlockId, setEntryBlockId] = useState('')
  const [testPayments, setTestPayments] = useState(false)
  useEffect(() => setTestPayments(false), [open, serviceId, workflowId])
  const [errorMessage, setErrorMessage] = useState<string | null>(null)

  const workflowsQuery = useQuery({
    queryKey: queryKeys.workflows(serviceId, ownerId),
    enabled: open && Boolean(serviceId && ownerId),
    queryFn: () => workflowsApi.listWorkflows({ userId: ownerId }),
  })

  const workflows = useMemo(
    () => (workflowsQuery.data?.workflows ?? []).filter((w) => w.serviceId === serviceId),
    [workflowsQuery.data, serviceId],
  )

  useEffect(() => {
    if (!open) {
      setErrorMessage(null)
      return
    }
    if (workflows.length === 0) {
      setWorkflowId('')
      return
    }
    if (!workflowId || !workflows.some((w) => w.workflowId === workflowId)) {
      setWorkflowId(workflows[0].workflowId)
    }
  }, [open, workflows, workflowId])

  const blocksQuery = useQuery({
    queryKey: queryKeys.workflowBlocks(workflowId, ownerId),
    enabled: open && Boolean(workflowId && ownerId),
    queryFn: () => workflowBlocksApi.listWorkflowBlocks({ workflowId, userId: ownerId }),
  })

  const entryBlocks = useMemo(() => {
    const blocks = blocksQuery.data?.blocks ?? []
    const strict = blocks.filter(isEntryBlock)
    const candidates = strict.length > 0 ? strict : blocks
    return candidates.map(parseEntryBlock)
  }, [blocksQuery.data])

  useEffect(() => {
    if (entryBlocks.length === 0) {
      setEntryBlockId('')
      return
    }
    if (!entryBlockId || !entryBlocks.some((b) => b.id === entryBlockId)) {
      setEntryBlockId(entryBlocks[0].id)
    }
  }, [entryBlocks, entryBlockId])

  const startMutation = useMutation({
    mutationFn: () => {
      const request = {
        userId: ownerId,
        startWorkflowRunRequest: {
          runId: crypto.randomUUID(),
          workflowId,
          entryBlockId,
          dialogId,
          clientId,
        },
      }
      return testPayments
        ? workflowRunsApi.startWorkflowTestRun(request)
        : workflowRunsApi.startWorkflowRun(request)
    },
    onSuccess: (run) => {
      upsertSessionRun(run, { serviceId, entryBlockId, dialogId, clientId })
      toast.success(`Сценарий запущен (#${shortUuid(run.runId)})`)
      setErrorMessage(null)
      void queryClient.invalidateQueries({ queryKey: ['workflow-runs', serviceId] })
      void queryClient.invalidateQueries({ queryKey: ['message-run'] })
      void queryClient.invalidateQueries({ queryKey: queryKeys.messages(serviceId, dialogId) })
      void queryClient.invalidateQueries({ queryKey: ['dialogs', serviceId] })
      onStarted?.(run)
      onOpenChange(false)
    },
    onError: async (err) => {
      setErrorMessage(await extractApiError(err))
    },
  })

  const handleSubmit = (e: FormEvent) => {
    e.preventDefault()
    if (!workflowId || !entryBlockId || !clientId || startMutation.isPending) return
    setErrorMessage(null)
    startMutation.mutate()
  }

  return (
    <Modal
      open={open}
      onOpenChange={onOpenChange}
      title="Запустить сценарий"
      description={`Диалог #${shortUuid(dialogId)}`}
    >
      <form onSubmit={handleSubmit} className="space-y-4">
        {!clientId && (
          <div className="rounded-lg border border-domain-danger/30 bg-domain-danger/10 px-3 py-2 text-xs text-domain-danger">
            У диалога отсутствует участник (clientId). Добавьте клиента к диалогу, чтобы запустить
            сценарий.
          </div>
        )}

        <div className="space-y-1.5">
          <Label>Воркфлоу</Label>
          {workflowsQuery.isLoading ? (
            <div className="text-xs text-muted">Загрузка сценариев…</div>
          ) : workflows.length === 0 ? (
            <div className="rounded-lg border border-border bg-subtle px-3 py-2 text-xs text-muted">
              У сервиса пока нет сохранённых сценариев.
            </div>
          ) : (
            <select
              required
              value={workflowId}
              onChange={(e) => {
                setWorkflowId(e.target.value)
                setEntryBlockId('')
              }}
              className="flex h-9 w-full rounded-lg border border-border-strong bg-background px-3 text-sm text-foreground focus:outline-none"
            >
              {workflows.map((wf) => (
                <option key={wf.workflowId} value={wf.workflowId}>
                  {shortUuid(wf.workflowId)}
                </option>
              ))}
            </select>
          )}
        </div>

        {workflowId && (
          <div className="space-y-1.5">
            <Label>Входной блок (entry)</Label>
            {blocksQuery.isLoading ? (
              <div className="text-xs text-muted">Загрузка блоков…</div>
            ) : entryBlocks.length === 0 ? (
              <div className="rounded-lg border border-border bg-subtle px-3 py-2 text-xs text-muted">
                В этом сценарии нет входных блоков (scope=entry).
              </div>
            ) : (
              <select
                required
                value={entryBlockId}
                onChange={(e) => setEntryBlockId(e.target.value)}
                className="flex h-9 w-full rounded-lg border border-border-strong bg-background px-3 text-sm text-foreground focus:outline-none"
              >
                {entryBlocks.map((b) => (
                  <option key={b.id} value={b.id}>
                    {b.label}
                  </option>
                ))}
              </select>
            )}
          </div>
        )}

        {open && (testPayments || blocksQuery.data?.blocks.some(block => block.type === 'create_invoice')) && (
          <TestPaymentOption serviceId={serviceId} checked={testPayments} onChange={setTestPayments} disabled={startMutation.isPending} />
        )}

        {errorMessage && (
          <div className="rounded-lg border border-domain-danger/30 bg-domain-danger/10 px-3 py-2 text-xs text-domain-danger">
            {errorMessage}
          </div>
        )}

        <div className="flex justify-end gap-2 pt-2">
          <Button type="button" variant="ghost" onClick={() => onOpenChange(false)}>
            Отмена
          </Button>
          <Button
            type="submit"
            disabled={!workflowId || !entryBlockId || !clientId || startMutation.isPending}
          >
            <Play className="h-3.5 w-3.5" />
            {startMutation.isPending ? 'Запуск…' : testPayments ? 'Запустить с тестовой кассой' : 'Запустить'}
          </Button>
        </div>
      </form>
    </Modal>
  )
}
