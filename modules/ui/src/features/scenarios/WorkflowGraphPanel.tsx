import { useMutation, useQueryClient } from '@tanstack/react-query'
import {
  AlertTriangle,
  ArrowRight,
  Check,
  ChevronDown,
  ChevronUp,
  Code2,
  GitBranch,
  Link2,
  Play,
  RotateCcw,
  Save,
  Trash2,
} from 'lucide-react'
import { useEffect, useMemo, useState } from 'react'
import type { WorkflowBlockDto, WorkflowDto } from 's1-ui-api'
import { toast } from 'sonner'
import {
  Badge,
  Button,
  ConfirmDialog,
  CopyChip,
  EmptyState,
  JsonViewer,
  MermaidDiagram,
  Textarea,
  type BadgeProps,
  type MermaidDirection,
} from '@/components/ui'
import { extractApiError, extractValidationError, workflowsApi } from '@/lib/api'
import { queryKeys } from '@/lib/query-keys'
import { cn } from '@/lib/utils'
import {
  extractBlockTransitions,
  isEntryBlock,
  hasPaymentBlocks,
  isRunnableFallbackBlock,
  orderWorkflowBlocks,
  parseBlockMetadata,
  type BlockTransition,
  type ParsedBlockMeta,
} from './demo-workflows'
import { ComponentExplorer } from './ComponentExplorer'
import { buildWorkflowMermaid } from './mermaid-builders'

const BLOCK_TYPE_VARIANT: Record<string, BadgeProps['variant']> = {
  command: 'scenario',
  wait_message: 'ui',
  wait_payment: 'ui',
  send_message: 'analytics',
  condition: 'copilot',
  create_invoice: 'platform',
  generate_audio: 'copilot',
  generate_video: 'copilot',
  set_value: 'default',
  add_value: 'default',
}

const TRANSITION_STYLE: Record<BlockTransition['kind'], string> = {
  next: 'border-domain-analytics/30 bg-domain-analytics/10 text-domain-analytics hover:bg-domain-analytics/18',
  default: 'border-border-strong bg-elevated text-foreground hover:bg-elevated/80',
  cases: 'border-domain-copilot/30 bg-domain-copilot/10 text-domain-copilot hover:bg-domain-copilot/18',
  onSucceeded:
    'border-domain-analytics/30 bg-domain-analytics/10 text-domain-analytics hover:bg-domain-analytics/18',
  onCanceled:
    'border-domain-scenario/30 bg-domain-scenario/10 text-domain-scenario hover:bg-domain-scenario/18',
  onError:
    'border-domain-danger/30 bg-domain-danger/10 text-domain-danger hover:bg-domain-danger/18',
}

function formatRefOrValue(val: unknown): string {
  if (val === null) return 'null'
  if (typeof val === 'string') return val
  if (typeof val === 'number' || typeof val === 'boolean') return String(val)
  if (val && typeof val === 'object' && 'ref' in val) {
    return `ref(${String((val as { ref: unknown }).ref)})`
  }
  return JSON.stringify(val)
}

function BlockMetaPreview({
  type,
  meta,
  parseError,
}: {
  type: string
  meta: ParsedBlockMeta | null
  parseError?: string
}) {
  if (parseError) {
    return (
      <div className="rounded-lg border border-domain-danger/30 bg-domain-danger/8 px-2.5 py-1.5 font-mono text-[11px] text-domain-danger">
        Ошибка metadata: {parseError}
      </div>
    )
  }
  if (!meta) return null

  const chips: { label: string; value: string }[] = []

  if (typeof meta.command === 'string') {
    chips.push({ label: 'command', value: meta.command })
  }
  if (typeof meta.scope === 'string') {
    chips.push({ label: 'scope', value: meta.scope })
  }
  if (typeof meta.saveAs === 'string') {
    chips.push({ label: 'saveAs', value: `input.${meta.saveAs}` })
  }
  if (typeof meta.priority === 'number') {
    chips.push({ label: 'priority', value: String(meta.priority) })
  }
  if (meta.paymentId !== undefined) {
    chips.push({ label: 'paymentId', value: formatRefOrValue(meta.paymentId) })
  }
  if (typeof meta.model === 'string') {
    chips.push({ label: 'model', value: meta.model })
  }
  if (
    (type === 'set_value' || type === 'add_value') &&
    typeof meta.ref === 'string' &&
    meta.value !== undefined
  ) {
    chips.push({
      label: type === 'add_value' ? 'add' : 'set',
      value: `${meta.ref} ${type === 'add_value' ? '+=' : '='} ${formatRefOrValue(meta.value)}`,
    })
  }
  if (
    meta.amount &&
    typeof meta.amount === 'object' &&
    'value' in meta.amount &&
    'currency' in meta.amount
  ) {
    const amt = meta.amount as { value: unknown; currency: unknown }
    chips.push({ label: 'amount', value: `${String(amt.value)} ${String(amt.currency)}` })
  }

  const textPreview = meta.text !== undefined ? formatRefOrValue(meta.text) : null
  const mediaPreview = meta.media !== undefined ? formatRefOrValue(meta.media) : null

  const buttons = Array.isArray(meta.buttons)
    ? (meta.buttons as Array<{ text?: unknown; command?: unknown; url?: unknown }>)
    : []

  const cases = Array.isArray(meta.cases)
    ? (meta.cases as Array<{
        predicate?: unknown
        ref?: unknown
        transform?: unknown
        value?: unknown
      }>)
    : []

  return (
    <div className="space-y-2">
      {chips.length > 0 && (
        <div className="flex flex-wrap gap-1.5">
          {chips.map((c) => (
            <span
              key={`${c.label}-${c.value}`}
              className="inline-flex items-center gap-1 rounded-md border border-border bg-subtle px-2 py-0.5 font-mono text-[11px]"
            >
              <span className="text-muted">{c.label}:</span>
              <span className="text-foreground">{c.value}</span>
            </span>
          ))}
        </div>
      )}

      {textPreview && (
        <div className="rounded-lg border border-border bg-subtle/70 px-3 py-2 text-xs text-secondary">
          <span className="mr-1.5 font-mono text-[10px] uppercase tracking-wider text-muted">
            text
          </span>
          <span className="break-words text-foreground">{textPreview}</span>
        </div>
      )}

      {mediaPreview && (
        <div className="rounded-lg border border-border bg-subtle/70 px-3 py-2 font-mono text-[11px] text-secondary">
          <span className="mr-1.5 text-[10px] uppercase tracking-wider text-muted">media</span>
          <span className="text-foreground">{mediaPreview}</span>
        </div>
      )}

      {buttons.length > 0 && (
        <div className="flex flex-wrap items-center gap-1.5">
          <span className="font-mono text-[10px] uppercase tracking-wider text-muted">
            buttons:
          </span>
          {buttons.map((btn, idx) => (
            <span
              key={`${String(btn.text ?? idx)}-${idx}`}
              className="inline-flex items-center gap-1 rounded-md border border-border-strong bg-elevated px-2 py-0.5 text-[11px] text-foreground"
            >
              <span>{String(btn.text ?? 'Кнопка')}</span>
              <span className="font-mono text-[10px] text-muted">
                {btn.command ? String(btn.command) : btn.url ? formatRefOrValue(btn.url) : ''}
              </span>
            </span>
          ))}
        </div>
      )}

      {cases.length > 0 && (
        <div className="space-y-1 rounded-lg border border-border bg-subtle/60 px-2.5 py-2 font-mono text-[11px]">
          {cases.map((branch, idx) => (
            <div key={idx} className="flex flex-wrap items-center gap-1.5 text-secondary">
              <span className="text-muted">if</span>
              <span className="text-foreground">
                {branch.transform === 'length'
                  ? `len(${String(branch.ref ?? '')})`
                  : String(branch.ref ?? '')}
              </span>
              <span className="text-domain-copilot">{String(branch.predicate ?? '')}</span>
              <span className="text-foreground">{String(branch.value ?? '')}</span>
            </div>
          ))}
        </div>
      )}
    </div>
  )
}

export function WorkflowGraphPanel({
  workflow,
  blocks,
  blocksLoading,
  serviceId,
  userId,
  onStartRun,
  onDeleted,
}: {
  workflow: WorkflowDto
  blocks: WorkflowBlockDto[]
  blocksLoading: boolean
  serviceId: string
  userId?: string
  onStartRun: (entryBlockId?: string) => void
  onDeleted: (deletedWorkflowId: string) => void
}) {
  const queryClient = useQueryClient()
  const [editorMode, setEditorMode] = useState(false)
  const [jsonText, setJsonText] = useState('')
  const [validationError, setValidationError] = useState<{
    message: string
    details?: unknown
  } | null>(null)
  const [confirmDeleteOpen, setConfirmDeleteOpen] = useState(false)
  const [direction, setDirection] = useState<MermaidDirection>('TD')
  const [showDataRefs, setShowDataRefs] = useState(false)
  const [selectedBlockId, setSelectedBlockId] = useState<string | null>(null)
  const [showBlockJson, setShowBlockJson] = useState(false)

  const orderedBlocks = useMemo(() => orderWorkflowBlocks(blocks), [blocks])
  const blockIds = useMemo(() => new Set(blocks.map((b) => b.id)), [blocks])
  const runnableBlocks = useMemo(() => {
    const strict = orderedBlocks.filter(isEntryBlock)
    return strict.length > 0 || hasPaymentBlocks(orderedBlocks) ? strict : orderedBlocks.filter(isRunnableFallbackBlock)
  }, [orderedBlocks])

  const defaultSelectedId = useMemo(() => {
    const entry = orderedBlocks.find(isEntryBlock)
    return entry?.id ?? orderedBlocks[0]?.id ?? null
  }, [orderedBlocks])

  const activeSelectedId = useMemo(() => {
    if (selectedBlockId && blockIds.has(selectedBlockId)) return selectedBlockId
    return defaultSelectedId
  }, [selectedBlockId, blockIds, defaultSelectedId])

  const selectedBlock = useMemo(
    () => orderedBlocks.find((b) => b.id === activeSelectedId) ?? null,
    [orderedBlocks, activeSelectedId],
  )

  const selectedIndex = useMemo(
    () => (selectedBlock ? orderedBlocks.findIndex((b) => b.id === selectedBlock.id) : -1),
    [orderedBlocks, selectedBlock],
  )

  const mermaid = useMemo(
    () =>
      buildWorkflowMermaid({
        blocks,
        direction,
        showDataRefs,
        selectedBlockId: activeSelectedId,
      }),
    [blocks, direction, showDataRefs, activeSelectedId],
  )

  useEffect(() => {
    setEditorMode(false)
    setValidationError(null)
    setSelectedBlockId(null)
    setShowBlockJson(false)
    setJsonText(JSON.stringify(blocks, null, 2))
  }, [workflow.workflowId])

  useEffect(() => {
    if (!editorMode) {
      setJsonText(JSON.stringify(blocks, null, 2))
    }
  }, [blocks, editorMode])

  const handleSelectBlock = (targetId: string) => {
    if (!blockIds.has(targetId)) {
      toast.warning(`Блок «${targetId}» не найден в графе`)
      return
    }
    setSelectedBlockId(targetId)
  }

  const publishMutation = useMutation({
    mutationFn: async () => {
      let parsed: unknown
      try {
        parsed = JSON.parse(jsonText)
      } catch (err) {
        throw new Error(
          `Ошибка синтаксиса JSON: ${err instanceof Error ? err.message : 'некорректный JSON'}`,
        )
      }
      if (!Array.isArray(parsed) || parsed.length === 0) {
        throw new Error('Граф должен быть непустым массивом блоков WorkflowBlockDto')
      }
      return workflowsApi.publishWorkflowGraph({
        workflowId: workflow.workflowId,
        userId,
        publishWorkflowGraphRequest: {
          serviceId,
          blocks: parsed as WorkflowBlockDto[],
        },
      })
    },
    onSuccess: () => {
      setValidationError(null)
      void queryClient.invalidateQueries({ queryKey: queryKeys.workflows(serviceId, userId) })
      void queryClient.invalidateQueries({
        queryKey: queryKeys.workflowBlocks(workflow.workflowId, userId),
      })
      toast.success('Граф сценария сохранён')
      setEditorMode(false)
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

  const deleteMutation = useMutation({
    mutationFn: () =>
      workflowsApi.deleteWorkflow({
        workflowId: workflow.workflowId,
        userId,
      }),
    onSuccess: () => {
      setConfirmDeleteOpen(false)
      void queryClient.invalidateQueries({ queryKey: queryKeys.workflows(serviceId, userId) })
      toast.success('Сценарий удалён')
      onDeleted(workflow.workflowId)
    },
    onError: async (err) => {
      toast.error(await extractApiError(err))
    },
  })

  const handleFormatJson = () => {
    try {
      const parsed = JSON.parse(jsonText)
      setJsonText(JSON.stringify(parsed, null, 2))
      setValidationError(null)
    } catch (err) {
      setValidationError({
        message: `Ошибка синтаксиса JSON: ${err instanceof Error ? err.message : 'некорректный JSON'}`,
      })
    }
  }

  const selectedMeta = useMemo(
    () => (selectedBlock ? parseBlockMetadata(selectedBlock.metadata) : null),
    [selectedBlock],
  )
  const selectedTransitions = useMemo(
    () => extractBlockTransitions(selectedMeta?.parsed ?? null),
    [selectedMeta],
  )
  const selectedIsEntry = selectedBlock ? isEntryBlock(selectedBlock) : false
  const selectedIsRunnable = selectedBlock
    ? selectedIsEntry || selectedBlock.type === 'wait_message'
    : false

  return (
    <div className="flex min-h-0 flex-1 flex-col overflow-hidden rounded-xl border border-border bg-surface">
      <div className="flex flex-wrap items-center justify-between gap-3 border-b border-border px-5 py-3.5">
        <div className="min-w-0 space-y-1">
          <div className="flex flex-wrap items-center gap-2">
            <CopyChip value={workflow.workflowId} full />
            <Badge variant="scenario" className="font-mono text-[10px] tabular-nums">
              {blocks.length} бл.
            </Badge>
          </div>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          {runnableBlocks.length > 0 && (
            <Button
              size="sm"
              variant="primary"
              onClick={() => onStartRun(runnableBlocks[0].id)}
            >
              <Play className="h-3.5 w-3.5" />
              Запустить
            </Button>
          )}
          <Button
            size="sm"
            variant={editorMode ? 'secondary' : 'outline'}
            onClick={() => {
              setValidationError(null)
              setEditorMode((v) => !v)
            }}
          >
            <Code2 className="h-3.5 w-3.5" />
            {editorMode ? 'Граф блоков' : 'Редактировать граф JSON'}
          </Button>
          <Button
            size="sm"
            variant="danger"
            onClick={() => setConfirmDeleteOpen(true)}
            disabled={deleteMutation.isPending}
          >
            <Trash2 className="h-3.5 w-3.5" />
            Удалить
          </Button>
        </div>
      </div>

      <div className="min-h-0 flex-1 overflow-y-auto p-5">
        {blocksLoading ? (
          <div className="space-y-3">
            {[1, 2, 3].map((i) => (
              <div
                key={i}
                className="h-24 animate-pulse rounded-xl border border-border bg-subtle/60"
              />
            ))}
          </div>
        ) : editorMode ? (
          <div className="space-y-3">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div className="text-xs text-secondary">
                Редактируйте массив <code className="font-mono text-foreground">WorkflowBlockDto[]</code>{' '}
                и сохраните атомарно через <code className="font-mono">publishWorkflowGraph</code>.
              </div>
              <div className="flex items-center gap-2">
                <Button type="button" size="sm" variant="ghost" onClick={handleFormatJson}>
                  <Check className="h-3.5 w-3.5" />
                  Форматировать
                </Button>
                <Button
                  type="button"
                  size="sm"
                  variant="ghost"
                  onClick={() => {
                    setJsonText(JSON.stringify(blocks, null, 2))
                    setValidationError(null)
                  }}
                >
                  <RotateCcw className="h-3.5 w-3.5" />
                  Сбросить
                </Button>
                <Button
                  type="button"
                  size="sm"
                  disabled={publishMutation.isPending}
                  onClick={() => {
                    setValidationError(null)
                    publishMutation.mutate()
                  }}
                >
                  <Save className="h-3.5 w-3.5" />
                  {publishMutation.isPending ? 'Сохранение…' : 'Сохранить граф'}
                </Button>
              </div>
            </div>

            {validationError && (
              <div className="space-y-2 rounded-xl border border-domain-danger/35 bg-domain-danger/8 p-3.5 text-xs">
                <div className="flex items-start gap-2 text-domain-danger">
                  <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0" />
                  <div className="min-w-0 flex-1">
                    <div className="font-semibold">Ошибка валидации графа (422)</div>
                    <p className="mt-0.5 break-words text-foreground">{validationError.message}</p>
                  </div>
                </div>
                {validationError.details !== undefined && (
                  <JsonViewer
                    data={validationError.details}
                    title="Детали валидации (metadata)"
                    maxHeightClass="max-h-40"
                  />
                )}
              </div>
            )}

            <Textarea
              value={jsonText}
              onChange={(e) => setJsonText(e.target.value)}
              className="min-h-[420px] font-mono text-xs leading-relaxed"
              spellCheck={false}
            />
          </div>
        ) : orderedBlocks.length === 0 ? (
          <EmptyState
            icon={<GitBranch className="h-5 w-5" />}
            title="В сценарии пока нет блоков"
            description="Откройте редактор графа JSON, чтобы добавить блоки и опубликовать граф."
            action={
              <Button size="sm" onClick={() => setEditorMode(true)}>
                <Code2 className="h-3.5 w-3.5" />
                Редактировать граф JSON
              </Button>
            }
          />
        ) : (
          <ComponentExplorer key={workflow.workflowId} selected={selectedBlock && selectedMeta?.parsed ? { ...selectedBlock, metadata: selectedMeta.parsed } : null}>
            <MermaidDiagram
              title="Граф переходов"
              code={mermaid.code}
              direction={direction}
              onDirectionChange={setDirection}
              onNodeClick={(nodeId) => {
                const block = mermaid.nodeMap.get(nodeId)
                if (block) {
                  setSelectedBlockId(block.id)
                }
              }}
              minHeightClass="min-h-[280px]"
              maxHeightClass="max-h-[480px]"
              toolbarExtra={
                mermaid.dataRefCount > 0 ? (
                  <button
                    type="button"
                    onClick={() => setShowDataRefs((v) => !v)}
                    className={cn(
                      'inline-flex items-center gap-1 rounded-lg border px-2 py-1 font-mono text-[10px] font-medium transition-colors cursor-pointer',
                      showDataRefs
                        ? 'border-domain-copilot/45 bg-domain-copilot/15 text-domain-copilot'
                        : 'border-border bg-surface text-secondary hover:border-border-strong hover:text-foreground',
                    )}
                    title="Показать или скрыть пунктирные связи данных { ref }"
                  >
                    <Link2 className="h-3 w-3" />
                    <span>Связи ref ({mermaid.dataRefCount})</span>
                  </button>
                ) : undefined
              }
            />

            {selectedBlock && selectedMeta && (
              <div className="rounded-xl border border-border bg-surface p-4 shadow-sm">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div className="flex flex-wrap items-center gap-2">
                    {selectedIndex >= 0 && (
                      <span className="font-mono text-[11px] text-muted tabular-nums">
                        {String(selectedIndex + 1).padStart(2, '0')} /{' '}
                        {String(orderedBlocks.length).padStart(2, '0')}
                      </span>
                    )}
                    <CopyChip value={selectedBlock.id} full />
                    <Badge
                      variant={BLOCK_TYPE_VARIANT[selectedBlock.type] ?? 'default'}
                      className="font-mono text-[10px]"
                    >
                      {selectedBlock.type}
                    </Badge>
                    {selectedIsEntry && (
                      <Badge variant="inverted" className="font-mono text-[10px]">
                        ENTRY
                      </Badge>
                    )}
                  </div>

                  <div className="flex flex-wrap items-center gap-1.5">
                    {selectedIsRunnable && (
                      <Button
                        size="sm"
                        variant={selectedIsEntry ? 'secondary' : 'ghost'}
                        onClick={() => onStartRun(selectedBlock.id)}
                      >
                        <Play className="h-3 w-3" />
                        Запустить с этого блока
                      </Button>
                    )}
                    <Button
                      size="sm"
                      variant="ghost"
                      onClick={() => setShowBlockJson((v) => !v)}
                    >
                      <Code2 className="h-3 w-3" />
                      <span>JSON</span>
                      {showBlockJson ? (
                        <ChevronUp className="h-3 w-3" />
                      ) : (
                        <ChevronDown className="h-3 w-3" />
                      )}
                    </Button>
                  </div>
                </div>

                {selectedTransitions.length > 0 && (
                  <div className="mt-3 flex flex-wrap items-center gap-1.5 border-t border-border pt-2.5">
                    <span className="mr-1 font-mono text-[10px] uppercase tracking-wider text-muted">
                      переходы
                    </span>
                    {selectedTransitions.map((t, tIdx) => {
                      const exists = blockIds.has(t.targetId)
                      return (
                        <button
                          key={`${t.label}-${t.targetId}-${tIdx}`}
                          type="button"
                          onClick={() => handleSelectBlock(t.targetId)}
                          className={cn(
                            'inline-flex items-center gap-1 rounded-full border px-2.5 py-0.5 font-mono text-[11px] transition-colors cursor-pointer',
                            exists
                              ? TRANSITION_STYLE[t.kind]
                              : 'border-domain-danger/40 bg-domain-danger/10 text-domain-danger',
                          )}
                          title={
                            exists
                              ? `Выбрать блок ${t.targetId}`
                              : `Блок ${t.targetId} отсутствует в графе`
                          }
                        >
                          <span>{t.label}</span>
                          <ArrowRight className="h-3 w-3 shrink-0" />
                          <span className="font-semibold">{t.targetId}</span>
                        </button>
                      )
                    })}
                  </div>
                )}

                <div className="mt-3">
                  <BlockMetaPreview
                    type={selectedBlock.type}
                    meta={selectedMeta.parsed}
                    parseError={selectedMeta.parseError}
                  />
                </div>

                {showBlockJson && (
                  <div className="mt-3">
                    <JsonViewer
                      data={selectedMeta.parsed ?? selectedBlock.metadata}
                      title={`metadata · ${selectedBlock.id}`}
                      maxHeightClass="max-h-48"
                    />
                  </div>
                )}
              </div>
            )}
          </ComponentExplorer>
        )}
      </div>

      <ConfirmDialog
        open={confirmDeleteOpen}
        onOpenChange={setConfirmDeleteOpen}
        title="Удалить сценарий?"
        description={`Воркфлоу ${workflow.workflowId} и все его блоки (${blocks.length}) будут удалены безвозвратно.`}
        confirmLabel="Удалить сценарий"
        pending={deleteMutation.isPending}
        onConfirm={() => deleteMutation.mutate()}
      />
    </div>
  )
}
