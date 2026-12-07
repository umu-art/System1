import { useMutation, useQueries, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  Activity,
  AlertTriangle,
  ArrowRight,
  GitBranch,
  Info,
  Layers,
  MessageSquare,
  Plus,
  RefreshCw,
  Search,
  Workflow,
} from 'lucide-react'
import { useEffect, useMemo, useState, type FormEvent } from 'react'
import type {
  ServiceClientDto,
  WorkflowBlockDto,
  WorkflowDto,
  WorkflowRunDto,
} from 's1-ui-api'
import {
  Badge,
  Button,
  CopyChip,
  EmptyState,
  Input,
  SegmentedTabs,
} from '@/components/ui'
import {
  clientsApi,
  extractApiError,
  workflowBlocksApi,
  workflowRunsApi,
  workflowsApi,
} from '@/lib/api'
import { useAppState } from '@/lib/app-state'
import { queryKeys } from '@/lib/query-keys'
import { upsertSessionRun, useSessionRuns } from '@/lib/session-runs'
import { cn, formatDateTime, shortUuid } from '@/lib/utils'
import { CreateWorkflowModal } from './CreateWorkflowModal'
import { summarizeEntryTriggers } from './demo-workflows'
import {
  RunInspectorDrawer,
  RunStatusBadge,
  type WorkflowRunStatus,
} from './RunInspectorDrawer'
import { StartRunModal } from './StartRunModal'
import { WorkflowGraphPanel } from './WorkflowGraphPanel'

type ViewMode = 'workflows' | 'runs'

const STATUS_FILTER_OPTIONS: Array<{ value: '' | WorkflowRunStatus; label: string }> = [
  { value: '', label: 'Все' },
  { value: 'waiting_message', label: 'waiting_message' },
  { value: 'waiting_payment', label: 'waiting_payment' },
  { value: 'waiting_http', label: 'waiting_http' },
  { value: 'completed', label: 'completed' },
  { value: 'failed', label: 'failed' },
]

export function ScenariosPage() {
  const queryClient = useQueryClient()
  const {
    activeServiceId,
    activeService,
    focusedWorkflowId,
    clearFocusedWorkflowId,
    focusedRunId,
    clearFocusedRunId,
    openDialogById,
  } = useAppState()

  const userId = activeService?.ownerId

  const [viewMode, setViewMode] = useState<ViewMode>('workflows')
  const [selectedWorkflowId, setSelectedWorkflowId] = useState<string>('')
  const [createOpen, setCreateOpen] = useState(false)

  const [startModalState, setStartModalState] = useState<{
    open: boolean
    workflowId: string
    entryBlockId?: string
  }>({ open: false, workflowId: '' })

  const [runStatusFilter, setRunStatusFilter] = useState<'' | WorkflowRunStatus>('')
  const [runWorkflowFilter, setRunWorkflowFilter] = useState<string>('')
  const [onlyWithDialog, setOnlyWithDialog] = useState(false)
  const [lookupRunId, setLookupRunId] = useState('')
  const [lookupError, setLookupError] = useState<string | null>(null)

  const [inspectedRunId, setInspectedRunId] = useState<string | null>(null)
  const [drawerOpen, setDrawerOpen] = useState(false)

  const sessionRuns = useSessionRuns()

  useEffect(() => {
    setSelectedWorkflowId('')
    setRunWorkflowFilter('')
    setRunStatusFilter('')
    setOnlyWithDialog(false)
    setLookupRunId('')
    setLookupError(null)
    setInspectedRunId(null)
    setDrawerOpen(false)
  }, [activeServiceId])

  useEffect(() => {
    if (focusedRunId) {
      setViewMode('runs')
      setInspectedRunId(focusedRunId)
      setDrawerOpen(true)
      clearFocusedRunId()
      if (focusedWorkflowId) {
        setSelectedWorkflowId(focusedWorkflowId)
        clearFocusedWorkflowId()
      }
      return
    }
    if (focusedWorkflowId) {
      setViewMode('workflows')
      setSelectedWorkflowId(focusedWorkflowId)
      clearFocusedWorkflowId()
    }
  }, [focusedRunId, focusedWorkflowId, clearFocusedRunId, clearFocusedWorkflowId])

  const workflowsQuery = useQuery({
    queryKey: queryKeys.workflows(activeServiceId, userId),
    enabled: Boolean(activeServiceId),
    queryFn: () =>
      workflowsApi.listWorkflows({
        userId,
      }),
  })

  const workflows = useMemo(
    () =>
      (workflowsQuery.data?.workflows ?? []).filter((w) => w.serviceId === activeServiceId),
    [workflowsQuery.data?.workflows, activeServiceId],
  )

  const workflowIds = useMemo(
    () => new Set(workflows.map((w) => w.workflowId)),
    [workflows],
  )

  const workflowBlocksQueries = useQueries({
    queries: workflows.map((wf) => ({
      queryKey: queryKeys.workflowBlocks(wf.workflowId, userId),
      enabled: Boolean(activeServiceId),
      staleTime: 15_000,
      queryFn: () =>
        workflowBlocksApi.listWorkflowBlocks({
          workflowId: wf.workflowId,
          userId,
        }),
    })),
  })

  const blocksByWorkflowId = useMemo(() => {
    const map = new Map<string, { blocks: WorkflowBlockDto[]; isLoading: boolean }>()
    workflows.forEach((wf, idx) => {
      const q = workflowBlocksQueries[idx]
      map.set(wf.workflowId, {
        blocks: q?.data?.blocks ?? [],
        isLoading: Boolean(q?.isLoading),
      })
    })
    return map
  }, [workflows, workflowBlocksQueries])

  useEffect(() => {
    if (workflows.length === 0) {
      setSelectedWorkflowId('')
      return
    }
    if (!selectedWorkflowId || !workflows.some((w) => w.workflowId === selectedWorkflowId)) {
      setSelectedWorkflowId(workflows[0].workflowId)
    }
  }, [workflows, selectedWorkflowId])

  const selectedWorkflow: WorkflowDto | undefined = workflows.find(
    (w) => w.workflowId === selectedWorkflowId,
  )
  const selectedWorkflowBlocksInfo = selectedWorkflow
    ? blocksByWorkflowId.get(selectedWorkflow.workflowId)
    : undefined

  const clientsQuery = useQuery({
    queryKey: queryKeys.clients(activeServiceId),
    enabled: Boolean(activeServiceId),
    staleTime: 30_000,
    queryFn: () =>
      clientsApi.listClients({
        serviceId: activeServiceId,
        page: 0,
        size: 100,
      }),
  })

  const clientMap = useMemo(
    () =>
      new Map<string, ServiceClientDto>(
        (clientsQuery.data?.items ?? []).map((c) => [c.clientId, c]),
      ),
    [clientsQuery.data?.items],
  )

  const serviceSessionRuns = useMemo(
    () =>
      sessionRuns.filter(
        (entry) => entry.serviceId === activeServiceId || workflowIds.has(entry.run.workflowId),
      ),
    [sessionRuns, activeServiceId, workflowIds],
  )

  const activeRunsCount = useMemo(
    () =>
      serviceSessionRuns.filter(
        (entry) =>
          entry.run.status === 'waiting_message' ||
          entry.run.status === 'waiting_payment' ||
          entry.run.status === 'waiting_http',
      ).length,
    [serviceSessionRuns],
  )

  const runsCountByWorkflow = useMemo(() => {
    const counts = new Map<string, number>()
    for (const entry of serviceSessionRuns) {
      counts.set(entry.run.workflowId, (counts.get(entry.run.workflowId) ?? 0) + 1)
    }
    return counts
  }, [serviceSessionRuns])

  const displayedRuns = useMemo(
    () =>
      serviceSessionRuns.filter((entry) => {
        if (runStatusFilter && entry.run.status !== runStatusFilter) return false
        if (runWorkflowFilter && entry.run.workflowId !== runWorkflowFilter) return false
        if (onlyWithDialog && !entry.dialogId) return false
        return true
      }),
    [serviceSessionRuns, onlyWithDialog, runStatusFilter, runWorkflowFilter],
  )

  const inspectedInitialRun: WorkflowRunDto | undefined = useMemo(() => {
    if (!inspectedRunId) return undefined
    return serviceSessionRuns.find((entry) => entry.run.runId === inspectedRunId)?.run
  }, [serviceSessionRuns, inspectedRunId])

  const lookupRunMutation = useMutation({
    mutationFn: (runId: string) =>
      workflowRunsApi.getWorkflowRun({
        runId,
        userId,
      }),
    onSuccess: (run) => {
      setLookupError(null)
      upsertSessionRun(run, { serviceId: activeServiceId })
      setLookupRunId('')
      setInspectedRunId(run.runId)
      setDrawerOpen(true)
    },
    onError: async (err) => {
      setLookupError(await extractApiError(err))
    },
  })

  const handleLookupRun = (e: FormEvent) => {
    e.preventDefault()
    const trimmed = lookupRunId.trim()
    if (!trimmed || lookupRunMutation.isPending) return
    setLookupError(null)
    lookupRunMutation.mutate(trimmed)
  }

  const handleRefreshAll = () => {
    void queryClient.invalidateQueries({ queryKey: queryKeys.workflows(activeServiceId, userId) })
    void queryClient.invalidateQueries({ queryKey: ['workflow-blocks'] })
    void queryClient.invalidateQueries({ queryKey: queryKeys.clients(activeServiceId) })
    if (inspectedRunId) {
      void queryClient.invalidateQueries({
        queryKey: queryKeys.workflowRun(inspectedRunId, userId),
      })
    }
  }

  const openRunDrawer = (run: WorkflowRunDto) => {
    setInspectedRunId(run.runId)
    setDrawerOpen(true)
  }

  if (!activeServiceId) {
    return (
      <div className="p-6">
        <EmptyState
          icon={<Workflow className="h-5 w-5" />}
          title="Сервис не выбран"
          description="Выберите или создайте сервис, чтобы просматривать сценарии, графы блоков и запуски."
        />
      </div>
    )
  }

  const isRefreshing = workflowsQuery.isFetching

  const startModalBlocks =
    (startModalState.workflowId
      ? blocksByWorkflowId.get(startModalState.workflowId)?.blocks
      : undefined) ?? []

  return (
    <div className="flex h-full min-h-0 flex-col gap-4 p-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex flex-wrap items-center gap-3">
          <SegmentedTabs
            layoutId="scenarios-view-mode"
            value={viewMode}
            onChange={setViewMode}
            options={[
              {
                value: 'workflows',
                label: 'Сценарии',
                badge: workflows.length,
                icon: <GitBranch className="h-3.5 w-3.5" />,
              },
              {
                value: 'runs',
                label: 'Запуски',
                badge: activeRunsCount,
                icon: <Activity className="h-3.5 w-3.5" />,
              },
            ]}
          />
          <span className="hidden text-xs text-muted sm:inline">
            Сервис: <span className="font-medium text-foreground">{activeService?.name}</span>
          </span>
        </div>

        <div className="flex items-center gap-2">
          <Button
            size="sm"
            variant="outline"
            onClick={handleRefreshAll}
            disabled={isRefreshing}
            title="Обновить сценарии и запуски"
          >
            <RefreshCw className={cn('h-3.5 w-3.5', isRefreshing && 'animate-spin')} />
            Обновить
          </Button>
          <Button size="sm" onClick={() => setCreateOpen(true)}>
            <Plus className="h-3.5 w-3.5" />
            Опубликовать сценарий
          </Button>
        </div>
      </div>

      {viewMode === 'workflows' ? (
        workflowsQuery.isLoading ? (
          <div className="grid min-h-0 flex-1 grid-cols-1 gap-4 lg:grid-cols-[320px_1fr]">
            <div className="h-80 animate-pulse rounded-xl border border-border bg-surface" />
            <div className="h-80 animate-pulse rounded-xl border border-border bg-surface" />
          </div>
        ) : workflows.length === 0 ? (
          <EmptyState
            icon={<Workflow className="h-5 w-5" />}
            title="У сервиса пока нет сценариев"
            description="Опубликуйте готовый демо-сценарий (/echo, /voice, /order) или создайте пустой воркфлоу."
            action={
              <Button size="sm" onClick={() => setCreateOpen(true)}>
                <Plus className="h-3.5 w-3.5" />
                Опубликовать сценарий
              </Button>
            }
          />
        ) : (
          <div className="grid min-h-0 flex-1 grid-cols-1 gap-4 lg:grid-cols-[320px_1fr]">
            <aside className="flex min-h-0 flex-col overflow-hidden rounded-xl border border-border bg-sidebar">
              <div className="flex items-center justify-between border-b border-border px-4 py-3">
                <span className="font-mono text-[11px] font-medium uppercase tracking-wider text-muted">
                  Воркфлоу ({workflows.length})
                </span>
              </div>
              <div className="min-h-0 flex-1 space-y-2 overflow-y-auto p-3">
                {workflows.map((wf) => {
                  const active = wf.workflowId === selectedWorkflowId
                  const info = blocksByWorkflowId.get(wf.workflowId)
                  const wfBlocks = info?.blocks ?? []
                  const triggers = summarizeEntryTriggers(wfBlocks)
                  const runCount = runsCountByWorkflow.get(wf.workflowId) ?? 0

                  return (
                    <div
                      key={wf.workflowId}
                      role="button"
                      tabIndex={0}
                      onClick={() => setSelectedWorkflowId(wf.workflowId)}
                      onKeyDown={(e) => {
                        if (e.key === 'Enter' || e.key === ' ') {
                          e.preventDefault()
                          setSelectedWorkflowId(wf.workflowId)
                        }
                      }}
                      className={cn(
                        'w-full rounded-xl border p-3.5 text-left transition-colors cursor-pointer focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-foreground/30',
                        active
                          ? 'border-domain-scenario/55 bg-domain-scenario/10'
                          : 'border-border bg-surface hover:border-border-strong hover:bg-elevated/40',
                      )}
                    >
                      <div className="flex items-center justify-between gap-2">
                        <CopyChip value={wf.workflowId} />
                        <div className="flex items-center gap-1">
                          <Badge variant="default" className="font-mono text-[10px] tabular-nums">
                            <Layers className="h-2.5 w-2.5" />
                            {info?.isLoading ? '…' : wfBlocks.length}
                          </Badge>
                          <Badge variant="outline" className="font-mono text-[10px] tabular-nums">
                            {runCount} зап.
                          </Badge>
                        </div>
                      </div>

                      <div className="mt-2.5 flex flex-wrap gap-1">
                        {triggers.length > 0 ? (
                          triggers.map((tr) => (
                            <Badge
                              key={tr}
                              variant="scenario"
                              className="font-mono text-[10px]"
                            >
                              {tr}
                            </Badge>
                          ))
                        ) : (
                          <span className="font-mono text-[11px] text-muted">
                            {info?.isLoading ? 'Загрузка триггеров…' : 'Нет entry-триггеров'}
                          </span>
                        )}
                      </div>
                    </div>
                  )
                })}
              </div>
            </aside>

            {selectedWorkflow ? (
              <WorkflowGraphPanel
                workflow={selectedWorkflow}
                blocks={selectedWorkflowBlocksInfo?.blocks ?? []}
                blocksLoading={Boolean(selectedWorkflowBlocksInfo?.isLoading)}
                serviceId={activeServiceId}
                userId={userId}
                onStartRun={(entryBlockId) =>
                  setStartModalState({
                    open: true,
                    workflowId: selectedWorkflow.workflowId,
                    entryBlockId,
                  })
                }
                onDeleted={(deletedId) => {
                  const next = workflows.find((w) => w.workflowId !== deletedId)
                  setSelectedWorkflowId(next?.workflowId ?? '')
                }}
              />
            ) : (
              <EmptyState
                icon={<GitBranch className="h-5 w-5" />}
                title="Выберите сценарий"
                description="Кликните на воркфлоу слева, чтобы исследовать граф блоков или запустить его."
              />
            )}
          </div>
        )
      ) : (
        <div className="flex min-h-0 flex-1 flex-col gap-3">
          <div className="flex items-start gap-2.5 rounded-xl border border-domain-scenario/30 bg-domain-scenario/8 px-4 py-3 text-xs text-secondary">
            <Info className="mt-0.5 h-4 w-4 shrink-0 text-domain-scenario" />
            <p className="leading-relaxed">
              Тут будет список запусков сценариев — в{' '}
              <code className="font-mono text-foreground">s1-workflow-engine</code> пока нет
              метода листинга всех запусков. Ниже отображаются запуски, стартованные или найденные
              по ID в текущей сессии.
            </p>
          </div>

          <div className="space-y-2.5 rounded-xl border border-border bg-surface px-4 py-3">
            <div className="flex flex-wrap items-center justify-between gap-3">
              <div className="flex flex-wrap items-center gap-1.5">
                {STATUS_FILTER_OPTIONS.map((opt) => {
                  const active = runStatusFilter === opt.value
                  return (
                    <button
                      key={opt.value || 'all'}
                      type="button"
                      onClick={() => setRunStatusFilter(opt.value)}
                      className={cn(
                        'inline-flex items-center gap-1.5 rounded-full border px-3 py-1 font-mono text-[11px] transition-colors cursor-pointer',
                        active
                          ? 'border-foreground/40 bg-inverted text-inverted-foreground'
                          : 'border-border bg-subtle text-secondary hover:border-border-strong hover:text-foreground',
                      )}
                    >
                      {opt.label}
                    </button>
                  )
                })}
              </div>

              <div className="flex flex-wrap items-center gap-2">
                <select
                  value={runWorkflowFilter}
                  onChange={(e) => setRunWorkflowFilter(e.target.value)}
                  aria-label="Фильтр по сценарию"
                  className="h-8 rounded-lg border border-border-strong bg-background px-2.5 font-mono text-xs text-foreground focus:outline-none"
                >
                  <option value="">Все сценарии</option>
                  {workflows.map((wf) => (
                    <option key={wf.workflowId} value={wf.workflowId}>
                      {shortUuid(wf.workflowId)}
                    </option>
                  ))}
                </select>

                <button
                  type="button"
                  onClick={() => setOnlyWithDialog((v) => !v)}
                  className={cn(
                    'inline-flex h-8 items-center gap-1.5 rounded-lg border px-3 text-xs font-medium transition-colors cursor-pointer',
                    onlyWithDialog
                      ? 'border-domain-ui/50 bg-domain-ui/12 text-domain-ui'
                      : 'border-border bg-subtle text-secondary hover:border-border-strong hover:text-foreground',
                  )}
                >
                  <MessageSquare className="h-3.5 w-3.5" />
                  Только с диалогом
                </button>

                <form onSubmit={handleLookupRun} className="flex items-center gap-1.5">
                  <Input
                    value={lookupRunId}
                    onChange={(e) => {
                      setLookupRunId(e.target.value)
                      if (lookupError) setLookupError(null)
                    }}
                    placeholder="Найти запуск по Run UUID…"
                    aria-label="Найти запуск по Run UUID"
                    className="h-8 w-64 font-mono text-xs"
                    disabled={lookupRunMutation.isPending}
                  />
                  <Button
                    type="submit"
                    size="sm"
                    variant="secondary"
                    disabled={!lookupRunId.trim() || lookupRunMutation.isPending}
                  >
                    <Search className="h-3.5 w-3.5" />
                    {lookupRunMutation.isPending ? 'Поиск…' : 'Найти'}
                  </Button>
                </form>
              </div>
            </div>

            {lookupError && (
              <div className="flex items-center gap-2 rounded-lg border border-domain-danger/35 bg-domain-danger/8 px-3 py-2 text-xs text-domain-danger">
                <AlertTriangle className="h-3.5 w-3.5 shrink-0" />
                <span className="break-words">{lookupError}</span>
              </div>
            )}
          </div>

          <div className="min-h-0 flex-1 overflow-auto rounded-xl border border-border bg-surface">
            {displayedRuns.length === 0 ? (
              <div className="p-6">
                <EmptyState
                  icon={<Activity className="h-5 w-5" />}
                  title="Запуски не найдены"
                  description="Запустите сценарий во вкладке «Сценарии» или найдите существующий запуск по Run UUID."
                  action={
                    workflows.length > 0 ? (
                      <Button size="sm" variant="outline" onClick={() => setViewMode('workflows')}>
                        Перейти к сценариям
                      </Button>
                    ) : undefined
                  }
                />
              </div>
            ) : (
              <table className="w-full min-w-[820px] border-collapse text-left text-xs">
                <thead>
                  <tr className="border-b border-border bg-subtle/60 font-mono text-[10px] uppercase tracking-wider text-muted">
                    <th className="px-4 py-2.5 font-medium">Статус</th>
                    <th className="px-4 py-2.5 font-medium">runId</th>
                    <th className="px-4 py-2.5 font-medium">entryBlockId</th>
                    <th className="px-4 py-2.5 font-medium">Блок / Ошибка</th>
                    <th className="px-4 py-2.5 font-medium">Сценарий</th>
                    <th className="px-4 py-2.5 font-medium">Диалог / Клиент</th>
                    <th className="px-4 py-2.5 font-medium text-right">В сессии с</th>
                  </tr>
                </thead>
                <tbody className="divide-y divide-border">
                  {displayedRuns.map((entry) => {
                    const { run } = entry
                    const client = entry.clientId ? clientMap.get(entry.clientId) : undefined
                    const isSelected = drawerOpen && inspectedRunId === run.runId

                    return (
                      <tr
                        key={run.runId}
                        onClick={() => openRunDrawer(run)}
                        className={cn(
                          'transition-colors hover:bg-elevated/45 cursor-pointer',
                          isSelected && 'bg-elevated/65',
                        )}
                      >
                        <td className="px-4 py-3 whitespace-nowrap">
                          <RunStatusBadge status={run.status} />
                        </td>

                        <td className="px-4 py-3 whitespace-nowrap">
                          <CopyChip value={run.runId} />
                        </td>

                        <td className="px-4 py-3 font-mono text-[11px] text-foreground">
                          {entry.entryBlockId ?? '—'}
                        </td>

                        <td className="max-w-[240px] px-4 py-3">
                          {run.status === 'failed' ? (
                            <div className="truncate font-mono text-[11px] text-domain-danger">
                              {run.blockId ? `${run.blockId}: ` : ''}
                              {run.error || 'failed'}
                            </div>
                          ) : (
                            <span className="font-mono text-[11px] text-secondary">
                              {run.blockId ?? '—'}
                            </span>
                          )}
                        </td>

                        <td className="px-4 py-3 whitespace-nowrap font-mono text-[11px] text-muted">
                          {shortUuid(run.workflowId)}
                        </td>

                        <td className="px-4 py-3 whitespace-nowrap">
                          {entry.dialogId ? (
                            <div className="flex items-center gap-2">
                              <span className="max-w-[140px] truncate text-xs font-medium text-foreground">
                                {client?.displayName ||
                                  (entry.clientId ? shortUuid(entry.clientId) : 'Клиент')}
                              </span>
                              <button
                                type="button"
                                onClick={(e) => {
                                  e.stopPropagation()
                                  openDialogById(
                                    entry.dialogId!,
                                    entry.serviceId ?? activeServiceId,
                                  )
                                }}
                                className="inline-flex items-center gap-1 rounded-md border border-domain-ui/35 bg-domain-ui/10 px-2 py-0.5 font-mono text-[10px] text-domain-ui transition-colors hover:bg-domain-ui/18 cursor-pointer"
                              >
                                <span>Диалог</span>
                                <ArrowRight className="h-2.5 w-2.5" />
                              </button>
                            </div>
                          ) : (
                            <Badge variant="default" className="font-mono text-[10px]">
                              Автономный
                            </Badge>
                          )}
                        </td>

                        <td className="px-4 py-3 text-right whitespace-nowrap font-mono text-[11px] text-muted tabular-nums">
                          {formatDateTime(entry.recordedAt)}
                        </td>
                      </tr>
                    )
                  })}
                </tbody>
              </table>
            )}
          </div>
        </div>
      )}

      <CreateWorkflowModal
        open={createOpen}
        onOpenChange={setCreateOpen}
        serviceId={activeServiceId}
        serviceName={activeService?.name || shortUuid(activeServiceId)}
        userId={userId}
        onCreated={(wf) => {
          setViewMode('workflows')
          setSelectedWorkflowId(wf.workflowId)
        }}
      />

      {startModalState.workflowId && (
        <StartRunModal
          open={startModalState.open}
          onOpenChange={(open) => setStartModalState((prev) => ({ ...prev, open }))}
          serviceId={activeServiceId}
          userId={userId}
          workflowId={startModalState.workflowId}
          blocks={startModalBlocks}
          initialEntryBlockId={startModalState.entryBlockId}
          onStarted={(run) => {
            setViewMode('runs')
            setInspectedRunId(run.runId)
            setDrawerOpen(true)
          }}
        />
      )}

      <RunInspectorDrawer
        open={drawerOpen}
        onOpenChange={setDrawerOpen}
        runId={inspectedRunId}
        initialRun={inspectedInitialRun}
        serviceId={activeServiceId}
        userId={userId}
        clientMap={clientMap}
      />
    </div>
  )
}
