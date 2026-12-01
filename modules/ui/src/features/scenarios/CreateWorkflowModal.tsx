import { useMutation, useQueryClient } from '@tanstack/react-query'
import { AlertTriangle, FileCode2, Sparkles, Workflow } from 'lucide-react'
import { useEffect, useState, type FormEvent } from 'react'
import type { WorkflowBlockDto, WorkflowDto } from 's1-ui-api'
import { toast } from 'sonner'
import { Badge, Button, JsonViewer, Label, Modal, Textarea } from '@/components/ui'
import { extractValidationError, workflowsApi } from '@/lib/api'
import { queryKeys } from '@/lib/query-keys'
import { cn } from '@/lib/utils'
import { DEMO_WORKFLOW_TEMPLATES } from './demo-workflows'

type CreateMode = 'template' | 'blank'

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
  const [mode, setMode] = useState<CreateMode>('template')
  const [selectedTemplateId, setSelectedTemplateId] = useState<string>(
    DEMO_WORKFLOW_TEMPLATES[0].id,
  )
  const [editBlocksJson, setEditBlocksJson] = useState(false)
  const [customJson, setCustomJson] = useState('')
  const [validationError, setValidationError] = useState<{
    message: string
    details?: unknown
  } | null>(null)

  const selectedTemplate =
    DEMO_WORKFLOW_TEMPLATES.find((t) => t.id === selectedTemplateId) ?? DEMO_WORKFLOW_TEMPLATES[0]

  useEffect(() => {
    if (!open) return
    setValidationError(null)
    setEditBlocksJson(false)
    setCustomJson(JSON.stringify(selectedTemplate.blocks, null, 2))
  }, [open, selectedTemplate])

  const handleSelectTemplate = (id: string) => {
    setSelectedTemplateId(id)
    setValidationError(null)
    const tpl = DEMO_WORKFLOW_TEMPLATES.find((t) => t.id === id)
    if (tpl) {
      setCustomJson(JSON.stringify(tpl.blocks, null, 2))
    }
  }

  const mutation = useMutation({
    mutationFn: async () => {
      if (mode === 'blank') {
        return workflowsApi.createWorkflow({
          userId,
          createWorkflowRequest: { serviceId },
        })
      }

      let blocks: WorkflowBlockDto[] = selectedTemplate.blocks
      if (editBlocksJson) {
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
        blocks = parsed as WorkflowBlockDto[]
      }

      const workflowId = crypto.randomUUID()
      return workflowsApi.publishWorkflowGraph({
        workflowId,
        userId,
        publishWorkflowGraphRequest: {
          serviceId,
          blocks,
        },
      })
    },
    onSuccess: (wf) => {
      setValidationError(null)
      void queryClient.invalidateQueries({ queryKey: queryKeys.workflows(serviceId, userId) })
      void queryClient.invalidateQueries({ queryKey: queryKeys.workflowBlocks(wf.workflowId, userId) })
      toast.success(
        mode === 'blank' ? 'Пустой сценарий создан' : `Сценарий «${selectedTemplate.name}» опубликован`,
      )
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
              setMode('template')
              setValidationError(null)
            }}
            className={cn(
              'flex items-start gap-2.5 rounded-xl border p-3 text-left transition-colors cursor-pointer',
              mode === 'template'
                ? 'border-domain-scenario/50 bg-domain-scenario/10'
                : 'border-border bg-subtle/60 hover:border-border-strong',
            )}
          >
            <Sparkles className="mt-0.5 h-4 w-4 shrink-0 text-domain-scenario" />
            <div>
              <div className="text-xs font-semibold text-foreground">Из демо-шаблона</div>
              <div className="mt-0.5 text-[11px] text-muted">
                Атомарная публикация готового графа
              </div>
            </div>
          </button>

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
        </div>

        {mode === 'template' ? (
          <div className="space-y-3">
            <div className="flex items-center justify-between">
              <Label>Шаблон сценария</Label>
              <button
                type="button"
                onClick={() => setEditBlocksJson((v) => !v)}
                className="inline-flex items-center gap-1 font-mono text-[11px] text-muted transition-colors hover:text-foreground cursor-pointer"
              >
                <FileCode2 className="h-3.5 w-3.5" />
                {editBlocksJson ? 'Скрыть редактор JSON' : 'Изменить JSON перед публикацией'}
              </button>
            </div>

            <div className="grid gap-2">
              {DEMO_WORKFLOW_TEMPLATES.map((tpl) => {
                const active = tpl.id === selectedTemplateId
                return (
                  <button
                    key={tpl.id}
                    type="button"
                    onClick={() => handleSelectTemplate(tpl.id)}
                    className={cn(
                      'flex items-start justify-between gap-3 rounded-xl border p-3 text-left transition-colors cursor-pointer',
                      active
                        ? 'border-domain-scenario/50 bg-domain-scenario/8'
                        : 'border-border bg-surface hover:border-border-strong hover:bg-elevated/40',
                    )}
                  >
                    <div className="min-w-0">
                      <div className="flex items-center gap-2">
                        <span className="text-xs font-semibold text-foreground">{tpl.name}</span>
                        <Badge variant="scenario" className="font-mono text-[10px]">
                          {tpl.commandBadge}
                        </Badge>
                      </div>
                      <p className="mt-1 text-[11px] leading-relaxed text-muted">
                        {tpl.description}
                      </p>
                    </div>
                    <Badge variant="default" className="shrink-0 font-mono text-[10px] tabular-nums">
                      {tpl.blocks.length} бл.
                    </Badge>
                  </button>
                )
              })}
            </div>

            {editBlocksJson && (
              <div className="space-y-1.5">
                <Label>Блоки графа (JSON-массив WorkflowBlockDto)</Label>
                <Textarea
                  value={customJson}
                  onChange={(e) => setCustomJson(e.target.value)}
                  className="min-h-[200px] font-mono text-[11px] leading-relaxed"
                  spellCheck={false}
                />
              </div>
            )}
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
