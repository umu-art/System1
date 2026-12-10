import { useMutation, useQueryClient } from '@tanstack/react-query'
import { AlertTriangle, FileCode2, Workflow } from 'lucide-react'
import { useEffect, useState, type FormEvent } from 'react'
import type { WorkflowBlockDto, WorkflowDto } from 's1-ui-api'
import { toast } from 'sonner'
import { Button, JsonViewer, Label, Modal, Textarea } from '@/components/ui'
import { extractValidationError, workflowsApi } from '@/lib/api'
import { queryKeys } from '@/lib/query-keys'
import { cn } from '@/lib/utils'

type CreateMode = 'blank' | 'json'

export function CreateWorkflowModal({
  open,
  onOpenChange,
  serviceId,
  serviceName,
  userId,
  onCreated,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  serviceId: string
  serviceName: string
  userId?: string
  onCreated: (workflow: WorkflowDto) => void
}) {
  const queryClient = useQueryClient()
  const [mode, setMode] = useState<CreateMode>('blank')
  const [customJson, setCustomJson] = useState('[]')
  const [validationError, setValidationError] = useState<{
    message: string
    details?: unknown
  } | null>(null)

  useEffect(() => {
    if (!open) return
    setValidationError(null)
    setCustomJson('[]')
  }, [open])

  const mutation = useMutation({
    mutationFn: async () => {
      if (mode === 'blank') {
        return workflowsApi.createWorkflow({
          userId,
          createWorkflowRequest: { serviceId },
        })
      }

      let parsed: unknown
      try {
        parsed = JSON.parse(customJson)
      } catch (err) {
        throw new Error(
          `Ошибка синтаксиса JSON: ${err instanceof Error ? err.message : 'некорректный JSON'}`,
        )
      }
      if (!Array.isArray(parsed) || parsed.length === 0) {
        throw new Error('JSON должен быть непустым массивом блоков WorkflowBlockDto')
      }

      const workflowId = crypto.randomUUID()
      return workflowsApi.publishWorkflowGraph({
        workflowId,
        userId,
        publishWorkflowGraphRequest: {
          serviceId,
          blocks: parsed as WorkflowBlockDto[],
        },
      })
    },
    onSuccess: (wf) => {
      setValidationError(null)
      void queryClient.invalidateQueries({ queryKey: queryKeys.workflows(serviceId, userId) })
      void queryClient.invalidateQueries({ queryKey: queryKeys.workflowBlocks(wf.workflowId, userId) })
      toast.success(mode === 'blank' ? 'Пустой сценарий создан' : 'Сценарий опубликован')
      onOpenChange(false)
      onCreated(wf)
    },
    onError: async (err) => {
      if (err instanceof Error && !('response' in err)) {
        setValidationError({ message: err.message })
        return
      }
      const parsed = await extractValidationError(err)
      setValidationError(parsed)
    },
  })

  const handleSubmit = (e: FormEvent) => {
    e.preventDefault()
    setValidationError(null)
    mutation.mutate()
  }

  return (
    <Modal
      open={open}
      onOpenChange={onOpenChange}
      title="Опубликовать сценарий"
      description={`Сервис: ${serviceName}`}
      className="max-w-2xl"
    >
      <form onSubmit={handleSubmit} className="space-y-4">
        <div className="grid grid-cols-2 gap-2">
          <button
            type="button"
            onClick={() => {
              setMode('blank')
              setValidationError(null)
            }}
            className={cn(
              'flex items-start gap-2.5 rounded-xl border p-3 text-left transition-colors cursor-pointer',
              mode === 'blank'
                ? 'border-foreground/40 bg-elevated'
                : 'border-border bg-subtle/60 hover:border-border-strong',
            )}
          >
            <Workflow className="mt-0.5 h-4 w-4 shrink-0 text-secondary" />
            <div>
              <div className="text-xs font-semibold text-foreground">Пустой сценарий</div>
              <div className="mt-0.5 text-[11px] text-muted">
                Создать оболочку и заполнить JSON позже
              </div>
            </div>
          </button>

          <button
            type="button"
            onClick={() => {
              setMode('json')
              setValidationError(null)
            }}
            className={cn(
              'flex items-start gap-2.5 rounded-xl border p-3 text-left transition-colors cursor-pointer',
              mode === 'json'
                ? 'border-domain-scenario/50 bg-domain-scenario/10'
                : 'border-border bg-subtle/60 hover:border-border-strong',
            )}
          >
            <FileCode2 className="mt-0.5 h-4 w-4 shrink-0 text-domain-scenario" />
            <div>
              <div className="text-xs font-semibold text-foreground">Из JSON-массива</div>
              <div className="mt-0.5 text-[11px] text-muted">
                Атомарная публикация массива блоков
              </div>
            </div>
          </button>
        </div>

        {mode === 'json' ? (
          <div className="space-y-1.5">
            <Label>Блоки графа (JSON-массив WorkflowBlockDto)</Label>
            <Textarea
              value={customJson}
              onChange={(e) => setCustomJson(e.target.value)}
              className="min-h-[200px] font-mono text-[11px] leading-relaxed"
              spellCheck={false}
            />
          </div>
        ) : (
          <div className="rounded-xl border border-border bg-subtle/60 p-3.5 text-xs leading-relaxed text-secondary">
            Будет создан пустой воркфлоу через <code className="font-mono">createWorkflow</code>.
            После создания вы сможете вставить или отредактировать массив блоков в редакторе графа
            JSON.
          </div>
        )}

        {validationError && (
          <div className="space-y-2 rounded-xl border border-domain-danger/35 bg-domain-danger/8 p-3.5 text-xs">
            <div className="flex items-start gap-2 text-domain-danger">
              <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0" />
              <div className="min-w-0 flex-1">
                <div className="font-semibold">Ошибка валидации сценария</div>
                <p className="mt-0.5 break-words text-foreground">{validationError.message}</p>
              </div>
            </div>
            {validationError.details !== undefined && (
              <JsonViewer
                data={validationError.details}
                title="Детали валидации (metadata)"
                maxHeightClass="max-h-36"
              />
            )}
          </div>
        )}

        <div className="flex justify-end gap-2 pt-2">
          <Button type="button" variant="ghost" onClick={() => onOpenChange(false)}>
            Отмена
          </Button>
          <Button type="submit" disabled={mutation.isPending}>
            {mutation.isPending
              ? 'Публикация…'
              : mode === 'blank'
                ? 'Создать сценарий'
                : 'Опубликовать'}
          </Button>
        </div>
      </form>
    </Modal>
  )
}
