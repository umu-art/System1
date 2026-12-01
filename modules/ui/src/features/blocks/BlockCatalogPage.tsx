import { useQuery } from '@tanstack/react-query'
import {
  AlertTriangle,
  ArrowRight,
  AudioLines,
  BookOpen,
  Box,
  Check,
  Copy,
  CreditCard,
  Film,
  GitBranch,
  KeyRound,
  List,
  Loader2,
  Lock,
  MessageSquareMore,
  Network,
  PlusCircle,
  Receipt,
  RefreshCw,
  Search,
  Send,
  Terminal,
  Variable,
  X,
} from 'lucide-react'
import { useEffect, useMemo, useState, type ReactNode } from 'react'
import type { WorkflowManifestTypeDto } from 's1-ui-api'
import {
  Badge,
  Button,
  Card,
  CardContent,
  CardHeader,
  CardTitle,
  CopyChip,
  EmptyState,
  Input,
  JsonViewer,
  MermaidDiagram,
  SegmentedTabs,
  StatusDot,
  type BadgeProps,
  type MermaidDirection,
} from '@/components/ui'
import { workflowBlocksApi } from '@/lib/api'
import { queryKeys } from '@/lib/query-keys'
import { cn } from '@/lib/utils'
import { BLOCK_OUTPUT_DOCS, buildBlockExample } from './block-examples'
import { buildBlockPortMermaid, buildCatalogPipelineMermaid } from './block-mermaid'
import {
  parseBlockSchema,
  type ParsedBlockSchema,
  type ParsedSchemaField,
} from './schema-parser'

type CategoryKey = 'all' | 'triggers' | 'communication' | 'logic' | 'integrations'
type ConcreteCategoryKey = Exclude<CategoryKey, 'all'> | 'other'
type CatalogViewMode = 'map' | 'list'
type DetailTab = 'spec' | 'ports' | 'example' | 'schema'

interface CategoryMeta {
  label: string
  badgeVariant: NonNullable<BadgeProps['variant']>
}

const CATEGORY_FILTER_PILLS: Array<{ key: CategoryKey; label: string }> = [
  { key: 'all', label: 'Все' },
  { key: 'triggers', label: 'Триггеры и ожидания' },
  { key: 'communication', label: 'Коммуникация' },
  { key: 'logic', label: 'Логика и память' },
  { key: 'integrations', label: 'Интеграции и генерация' },
]

const CATEGORY_META: Record<ConcreteCategoryKey, CategoryMeta> = {
  triggers: { label: 'Триггеры и ожидания', badgeVariant: 'scenario' },
  communication: { label: 'Коммуникация', badgeVariant: 'ui' },
  logic: { label: 'Логика и память', badgeVariant: 'copilot' },
  integrations: { label: 'Интеграции и генерация', badgeVariant: 'analytics' },
  other: { label: 'Прочее', badgeVariant: 'default' },
}

const TYPE_CATEGORY_MAP: Record<string, ConcreteCategoryKey> = {
  command: 'triggers',
  wait_message: 'triggers',
  wait_payment: 'triggers',
  send_message: 'communication',
  condition: 'logic',
  set_value: 'logic',
  add_value: 'logic',
  create_invoice: 'integrations',
  generate_audio: 'integrations',
  generate_video: 'integrations',
}

const ICON_ACCENT_MAP: Record<ConcreteCategoryKey, string> = {
  triggers: 'border-domain-scenario/25 bg-domain-scenario/10 text-domain-scenario',
  communication: 'border-domain-ui/25 bg-domain-ui/10 text-domain-ui',
  logic: 'border-domain-copilot/25 bg-domain-copilot/10 text-domain-copilot',
  integrations: 'border-domain-analytics/25 bg-domain-analytics/10 text-domain-analytics',
  other: 'border-border-strong bg-elevated text-secondary',
}

function getBlockIcon(type: string, className = 'h-4 w-4'): ReactNode {
  switch (type) {
    case 'command':
      return <Terminal className={className} />
    case 'wait_message':
      return <MessageSquareMore className={className} />
    case 'wait_payment':
      return <CreditCard className={className} />
    case 'send_message':
      return <Send className={className} />
    case 'set_value':
      return <Variable className={className} />
    case 'add_value':
      return <PlusCircle className={className} />
    case 'condition':
      return <GitBranch className={className} />
    case 'create_invoice':
      return <Receipt className={className} />
    case 'generate_audio':
      return <AudioLines className={className} />
    case 'generate_video':
      return <Film className={className} />
    default:
      return <Box className={className} />
  }
}

interface CatalogEntryItem {
  entry: WorkflowManifestTypeDto
  parsed: ParsedBlockSchema
  category: ConcreteCategoryKey
  entryCapable: boolean
}

const REF_CHEAT_SHEET = [
  {
    syntax: 'event.text',
    description: 'Текст текущего входящего сообщения или команды пользователя.',
  },
  {
    syntax: 'input.<name>',
    description: 'Входная переменная запуска (например, из wait_message.saveAs или set_value).',
  },
  {
    syntax: 'state.<name>',
    description: 'Состояние запуска: счётчики, флаги, накопленные черновики.',
  },
  {
    syntax: '<blockId>.result.<field>',
    description: 'Поле результата выполненного блока (либо <blockId>.result целиком, например для media).',
  },
]

export function BlockCatalogPage() {
  const [viewMode, setViewMode] = useState<CatalogViewMode>('map')
  const [mapDirection, setMapDirection] = useState<MermaidDirection>('TD')
  const [portDirection, setPortDirection] = useState<MermaidDirection>('LR')
  const [search, setSearch] = useState('')
  const [categoryFilter, setCategoryFilter] = useState<CategoryKey>('all')
  const [selectedType, setSelectedType] = useState<string>('')
  const [detailTab, setDetailTab] = useState<DetailTab>('spec')
  const [copiedDto, setCopiedDto] = useState(false)

  const manifestQuery = useQuery({
    queryKey: queryKeys.blockManifest(),
    queryFn: () => workflowBlocksApi.getWorkflowManifest(),
  })

  const items = useMemo<CatalogEntryItem[]>(() => {
    const blockTypes = manifestQuery.data?.blockTypes ?? []
    return blockTypes.map((entry) => {
      const parsed = parseBlockSchema(entry.schema)
      const category = TYPE_CATEGORY_MAP[entry.type] ?? 'other'
      const entryCapable =
        parsed.supportsEntryScope ||
        entry.type === 'command' ||
        entry.type === 'wait_message'
      return { entry, parsed, category, entryCapable }
    })
  }, [manifestQuery.data])

  const entryCapableCount = useMemo(
    () => items.filter((item) => item.entryCapable).length,
    [items],
  )

  const categoryCounts = useMemo(() => {
    const counts: Record<CategoryKey, number> = {
      all: items.length,
      triggers: 0,
      communication: 0,
      logic: 0,
      integrations: 0,
    }
    for (const item of items) {
      if (item.category !== 'other') {
        counts[item.category] += 1
      }
    }
    return counts
  }, [items])

  const filteredItems = useMemo(() => {
    const q = search.trim().toLowerCase()
    return items.filter((item) => {
      if (categoryFilter !== 'all' && item.category !== categoryFilter) {
        return false
      }
      if (!q) return true
      if (item.entry.type.toLowerCase().includes(q)) return true
      if (item.entry.description.toLowerCase().includes(q)) return true
      return item.parsed.searchableFieldNames.some((fieldName) =>
        fieldName.toLowerCase().includes(q),
      )
    })
  }, [items, categoryFilter, search])

  const visibleItems = viewMode === 'map' ? items : filteredItems

  useEffect(() => {
    if (visibleItems.length === 0) return
    const stillVisible = visibleItems.some((item) => item.entry.type === selectedType)
    if (!stillVisible) {
      setSelectedType(visibleItems[0].entry.type)
    }
  }, [visibleItems, selectedType])

  const activeItem = useMemo(
    () => visibleItems.find((item) => item.entry.type === selectedType) ?? visibleItems[0] ?? null,
    [visibleItems, selectedType],
  )

  const pipelineDiagram = useMemo(
    () =>
      buildCatalogPipelineMermaid(
        items.map((item) => item.entry),
        activeItem?.entry.type ?? selectedType,
        mapDirection,
      ),
    [items, activeItem?.entry.type, selectedType, mapDirection],
  )

  const portDiagramCode = useMemo(() => {
    if (!activeItem) return ''
    return buildBlockPortMermaid(
      activeItem.entry.type,
      activeItem.parsed,
      BLOCK_OUTPUT_DOCS[activeItem.entry.type],
      portDirection,
    )
  }, [activeItem, portDirection])

  const exampleBundle = useMemo(() => {
    if (!activeItem) return null
    return buildBlockExample(activeItem.entry.type, activeItem.parsed)
  }, [activeItem])

  const handleSelectType = (type: string) => {
    setSelectedType(type)
    setCopiedDto(false)
  }

  const handleCopyFullDto = async () => {
    if (!exampleBundle) return
    try {
      await navigator.clipboard.writeText(JSON.stringify(exampleBundle.block, null, 2))
      setCopiedDto(true)
      setTimeout(() => setCopiedDto(false), 1600)
    } catch {
      // ignore clipboard errors
    }
  }

  return (
    <div className="mx-auto max-w-7xl space-y-5 p-6">
      {/* Top telemetry & filter bar */}
      <div className="surface-card relative overflow-hidden rounded-xl p-5">
        <div className="bg-dot-grid pointer-events-none absolute inset-0 opacity-35" />
        <div className="relative space-y-4">
          <div className="flex flex-wrap items-start justify-between gap-3">
            <div className="space-y-1">
              <div className="flex flex-wrap items-center gap-2">
                <h2 className="text-base font-semibold tracking-tight text-foreground">
                  Каталог блоков сценариев
                </h2>
                <Badge variant="platform">Platform Debug</Badge>
                <Badge variant="outline" className="font-mono text-[10px]">
                  <StatusDot
                    tone={manifestQuery.isError ? 'danger' : 'analytics'}
                    pulse={manifestQuery.isFetching}
                  />
                  GET /api/workflow-validator/workflow/block/manifest
                </Badge>
              </div>
              <p className="text-xs text-muted">
                Живой манифест типов, JSON Schema Draft 2020-12 и переходов графа из{' '}
                <span className="font-mono text-secondary">s1-workflow-validator</span> и{' '}
                <span className="font-mono text-secondary">s1-workflow-engine</span>.
              </p>
            </div>

            <div className="flex flex-wrap items-center gap-2">
              <SegmentedTabs
                layoutId="block-catalog-view-mode"
                value={viewMode}
                onChange={setViewMode}
                options={[
                  {
                    value: 'map',
                    label: 'Карта пайплайна',
                    icon: <Network className="h-3.5 w-3.5" />,
                  },
                  {
                    value: 'list',
                    label: 'Список типов',
                    icon: <List className="h-3.5 w-3.5" />,
                    badge: items.length,
                  },
                ]}
              />
              <div className="inline-flex items-center gap-1.5 rounded-lg border border-border bg-subtle px-2.5 py-1 text-xs">
                <span className="text-muted">Entry-триггеры:</span>
                <span className="font-mono font-semibold text-domain-scenario tabular-nums">
                  {entryCapableCount}
                </span>
              </div>
              <Button
                size="sm"
                variant="secondary"
                disabled={manifestQuery.isFetching}
                onClick={() => void manifestQuery.refetch()}
              >
                <RefreshCw
                  className={cn('h-3.5 w-3.5', manifestQuery.isFetching && 'animate-spin')}
                />
                Обновить
              </Button>
            </div>
          </div>

          {viewMode === 'list' && (
            <div className="flex flex-col gap-3 lg:flex-row lg:items-center lg:justify-between">
              <div className="relative w-full lg:max-w-sm">
                <Search className="pointer-events-none absolute top-1/2 left-3 h-3.5 w-3.5 -translate-y-1/2 text-muted" />
                <Input
                  value={search}
                  onChange={(e) => setSearch(e.target.value)}
                  placeholder="Поиск по типу, описанию или полям схемы..."
                  className="pr-8 pl-8 text-xs"
                />
                {search && (
                  <button
                    type="button"
                    onClick={() => setSearch('')}
                    aria-label="Очистить поиск"
                    className="absolute top-1/2 right-2.5 -translate-y-1/2 text-muted hover:text-foreground cursor-pointer"
                  >
                    <X className="h-3.5 w-3.5" />
                  </button>
                )}
              </div>

              <div className="flex flex-wrap items-center gap-1.5">
                {CATEGORY_FILTER_PILLS.map((pill) => {
                  const active = categoryFilter === pill.key
                  return (
                    <button
                      key={pill.key}
                      type="button"
                      onClick={() => setCategoryFilter(pill.key)}
                      className={cn(
                        'inline-flex items-center gap-1.5 rounded-full border px-3 py-1 text-xs font-medium transition-colors cursor-pointer',
                        active
                          ? 'border-transparent bg-inverted text-inverted-foreground bezel-primary'
                          : 'border-border bg-subtle text-secondary hover:border-border-strong hover:text-foreground',
                      )}
                    >
                      <span>{pill.label}</span>
                      <span
                        className={cn(
                          'font-mono text-[10px] tabular-nums',
                          active ? 'text-inverted-muted' : 'text-muted',
                        )}
                      >
                        {categoryCounts[pill.key]}
                      </span>
                    </button>
                  )
                })}
              </div>
            </div>
          )}
        </div>
      </div>

      {/* Loading / Error / Empty states */}
      {manifestQuery.isLoading ? (
        <div className="surface-card flex min-h-[300px] items-center justify-center rounded-xl">
          <div className="flex items-center gap-2.5 text-xs text-muted">
            <Loader2 className="h-4 w-4 animate-spin" />
            <span>Загрузка манифеста блоков...</span>
          </div>
        </div>
      ) : manifestQuery.isError ? (
        <EmptyState
          icon={<AlertTriangle className="h-5 w-5 text-domain-danger" />}
          title="Не удалось загрузить манифест блоков"
          description="Проверьте доступность s1-workflow-validator по адресу GET /api/workflow-validator/workflow/block/manifest."
          action={
            <Button size="sm" variant="secondary" onClick={() => void manifestQuery.refetch()}>
              <RefreshCw className="h-3.5 w-3.5" />
              Повторить запрос
            </Button>
          }
        />
      ) : items.length === 0 ? (
        <EmptyState
          icon={<Box className="h-5 w-5" />}
          title="Манифест пуст"
          description="Сервис валидатора не вернул ни одного типа блока."
        />
      ) : viewMode === 'list' && filteredItems.length === 0 ? (
        <EmptyState
          icon={<Search className="h-5 w-5" />}
          title="Блоки не найдены"
          description="По текущему поисковому запросу или фильтру категорий нет подходящих блоков."
          action={
            <Button
              size="sm"
              variant="secondary"
              onClick={() => {
                setSearch('')
                setCategoryFilter('all')
              }}
            >
              Сбросить фильтры
            </Button>
          }
        />
      ) : (
        /* Master-detail two-column layout */
        <div className="grid grid-cols-1 items-start gap-4 lg:grid-cols-12">
          {/* Left pipeline map or list */}
          <div className={cn('space-y-3', viewMode === 'map' ? 'lg:col-span-6' : 'lg:col-span-5')}>
            {viewMode === 'map' ? (
              <>
                <MermaidDiagram
                  code={pipelineDiagram.code}
                  direction={mapDirection}
                  onDirectionChange={setMapDirection}
                  title="Пайплайн блоков"
                  minHeightClass="min-h-[380px]"
                  maxHeightClass="max-h-[600px]"
                  toolbarExtra={
                    <span className="hidden text-[10px] text-muted sm:inline">
                      Клик по узлу выбирает блок
                    </span>
                  }
                  onNodeClick={(nodeId) => {
                    const nextType = pipelineDiagram.nodeTypeMap.get(nodeId)
                    if (nextType) {
                      handleSelectType(nextType)
                    }
                  }}
                />

                <div className="surface-card rounded-xl p-3.5 space-y-2.5">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <span className="text-[11px] font-semibold uppercase tracking-wider text-muted">
                      Быстрый выбор типа
                    </span>
                    <div className="flex flex-wrap items-center gap-3 text-[10px] text-muted">
                      <span className="inline-flex items-center gap-1">
                        <span className="font-mono text-secondary">───›</span>
                        переход
                      </span>
                      <span className="inline-flex items-center gap-1">
                        <span className="font-mono text-domain-analytics">- - ›</span>
                        result / ref
                      </span>
                    </div>
                  </div>
                  <div className="flex flex-wrap gap-1.5">
                    {items.map((item) => {
                      const active = activeItem?.entry.type === item.entry.type
                      return (
                        <button
                          key={item.entry.type}
                          type="button"
                          onClick={() => handleSelectType(item.entry.type)}
                          className={cn(
                            'inline-flex items-center gap-1.5 rounded-lg border px-2.5 py-1 font-mono text-[11px] transition-colors cursor-pointer',
                            active
                              ? 'border-transparent bg-inverted text-inverted-foreground'
                              : 'border-border bg-subtle text-secondary hover:border-border-strong hover:text-foreground',
                          )}
                        >
                          {getBlockIcon(item.entry.type, 'h-3 w-3')}
                          <span>{item.entry.type}</span>
                        </button>
                      )
                    })}
                  </div>
                </div>
              </>
            ) : (
              <div className="space-y-2.5">
                {filteredItems.map((item) => {
                  const { entry, parsed, category, entryCapable } = item
                  const catMeta = CATEGORY_META[category]
                  const isSelected = activeItem?.entry.type === entry.type

                  return (
                    <button
                      key={entry.type}
                      type="button"
                      onClick={() => handleSelectType(entry.type)}
                      className={cn(
                        'surface-card w-full rounded-xl p-3.5 text-left transition-all duration-150 cursor-pointer',
                        isSelected
                      ? 'border-foreground/40 bg-elevated/60 ring-1 ring-foreground/15'
                      : 'hover:border-border-strong hover:bg-elevated/35',
                  )}
                >
                  <div className="flex items-start justify-between gap-2.5">
                    <div className="flex min-w-0 items-center gap-2.5">
                      <div
                        className={cn(
                          'flex h-8 w-8 shrink-0 items-center justify-center rounded-lg border',
                          ICON_ACCENT_MAP[category],
                        )}
                      >
                        {getBlockIcon(entry.type, 'h-4 w-4')}
                      </div>
                      <div className="min-w-0">
                        <div className="flex flex-wrap items-center gap-1.5">
                          <span className="font-mono text-xs font-semibold text-foreground">
                            {entry.type}
                          </span>
                          {entryCapable && (
                            <Badge variant="platform" className="px-2 py-0 text-[10px]">
                              entry
                            </Badge>
                          )}
                        </div>
                        <div className="mt-0.5">
                          <Badge variant={catMeta.badgeVariant} className="px-2 py-0 text-[10px]">
                            {catMeta.label}
                          </Badge>
                        </div>
                      </div>
                    </div>

                    <span className="shrink-0 font-mono text-[10px] text-muted tabular-nums">
                      {parsed.fields.length} пол.
                    </span>
                  </div>

                  <p className="mt-2.5 line-clamp-2 text-xs leading-relaxed text-secondary">
                    {entry.description}
                  </p>

                  {parsed.transitionPorts.length > 0 && (
                    <div className="mt-2.5 flex flex-wrap items-center gap-1.5">
                      {parsed.transitionPorts.map((port) => {
                        const chipLabel = port.isArrayBranch ? 'cases[]' : port.port
                        return (
                          <span
                            key={port.port}
                            className="inline-flex items-center gap-1 rounded-md border border-border bg-subtle px-1.5 py-0.5 font-mono text-[10px] text-muted"
                          >
                            <ArrowRight className="h-2.5 w-2.5 text-domain-scenario" />
                            <span>{chipLabel}</span>
                          </span>
                        )
                      })}
                    </div>
                  )}
                    </button>
                  )
                })}
              </div>
            )}
          </div>

          {/* Right detail inspector */}
          {activeItem && (
            <div
              className={cn(
                'surface-card min-w-0 rounded-xl lg:sticky lg:top-6',
                viewMode === 'map' ? 'lg:col-span-6' : 'lg:col-span-7',
              )}
            >
              <div className="border-b border-border p-5">
                <div className="flex flex-wrap items-start justify-between gap-3">
                  <div className="flex min-w-0 items-start gap-3">
                    <div
                      className={cn(
                        'flex h-10 w-10 shrink-0 items-center justify-center rounded-xl border',
                        ICON_ACCENT_MAP[activeItem.category],
                      )}
                    >
                      {getBlockIcon(activeItem.entry.type, 'h-5 w-5')}
                    </div>
                    <div className="min-w-0 space-y-1.5">
                      <div className="flex flex-wrap items-center gap-2">
                        <CopyChip value={activeItem.entry.type} full />
                        <Badge variant={CATEGORY_META[activeItem.category].badgeVariant}>
                          {CATEGORY_META[activeItem.category].label}
                        </Badge>
                        {activeItem.entryCapable && (
                          <Badge variant="platform">scope: entry</Badge>
                        )}
                      </div>
                      <p className="text-xs leading-relaxed text-secondary">
                        {activeItem.entry.description}
                      </p>
                    </div>
                  </div>
                </div>

                <div className="mt-4">
                  <SegmentedTabs
                    layoutId="block-catalog-tabs"
                    value={detailTab}
                    onChange={setDetailTab}
                    className="max-w-full overflow-x-auto"
                    options={[
                      {
                        value: 'spec',
                        label: 'Спецификация',
                        badge: activeItem.parsed.fields.length,
                      },
                      {
                        value: 'ports',
                        label: 'Схема портов',
                        badge: activeItem.parsed.transitionPorts.length,
                      },
                      { value: 'example', label: 'Шаблон блока' },
                      { value: 'schema', label: 'JSON Schema' },
                    ]}
                  />
                </div>
              </div>

              <div className="p-5">
                {detailTab === 'spec' && (
                  <SpecTabContent item={activeItem} />
                )}

                {detailTab === 'ports' && (
                  <div className="space-y-4">
                    <MermaidDiagram
                      code={portDiagramCode}
                      direction={portDirection}
                      onDirectionChange={setPortDirection}
                      compact
                      title={`Порты · ${activeItem.entry.type}`}
                      minHeightClass="min-h-[260px]"
                      maxHeightClass="max-h-[460px]"
                    />

                    <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-3">
                      <div className="inset-well rounded-lg px-3 py-2.5">
                        <div className="font-mono text-[10px] uppercase tracking-wider text-muted">
                          Вход
                        </div>
                        <div className="mt-1 text-xs font-medium text-foreground">
                          {activeItem.parsed.supportsEntryScope
                            ? 'Старт сценария (entry)'
                            : 'Переход из блока'}
                        </div>
                      </div>
                      <div className="inset-well rounded-lg px-3 py-2.5">
                        <div className="font-mono text-[10px] uppercase tracking-wider text-muted">
                          Исходящие порты
                        </div>
                        <div className="mt-1 font-mono text-xs font-medium text-foreground">
                          {activeItem.parsed.transitionPorts.length > 0
                            ? activeItem.parsed.transitionPorts.map((p) => p.port).join(', ')
                            : 'нет переходов'}
                        </div>
                      </div>
                      <div className="inset-well rounded-lg px-3 py-2.5">
                        <div className="font-mono text-[10px] uppercase tracking-wider text-muted">
                          Выход result
                        </div>
                        <div className="mt-1 font-mono text-xs font-medium text-domain-analytics">
                          {BLOCK_OUTPUT_DOCS[activeItem.entry.type]?.fields.length
                            ? `${BLOCK_OUTPUT_DOCS[activeItem.entry.type].fields.length} пол.`
                            : 'без result'}
                        </div>
                      </div>
                    </div>
                  </div>
                )}

                {detailTab === 'example' && exampleBundle && (
                  <div className="space-y-4">
                    <div className="flex flex-wrap items-center justify-between gap-2">
                      <div className="text-xs text-muted">
                        {exampleBundle.isFallback
                          ? 'Автоматически собранный шаблон по обязательным полям схемы.'
                          : 'Готовый к публикации объект WorkflowBlockDto для валидатора.'}
                      </div>
                      <Button
                        size="sm"
                        variant="secondary"
                        onClick={() => void handleCopyFullDto()}
                      >
                        {copiedDto ? (
                          <Check className="h-3.5 w-3.5 text-domain-analytics" />
                        ) : (
                          <Copy className="h-3.5 w-3.5" />
                        )}
                        {copiedDto ? 'JSON скопирован' : 'Копировать JSON'}
                      </Button>
                    </div>

                    <JsonViewer
                      title={`WorkflowBlockDto · ${activeItem.entry.type}`}
                      data={exampleBundle.block}
                    />

                    <JsonViewer
                      title="Распарсенный metadata"
                      data={exampleBundle.parsedMetadata}
                    />
                  </div>
                )}

                {detailTab === 'schema' && (
                  <div className="space-y-3">
                    {activeItem.parsed.parseError && (
                      <div className="flex items-center gap-2 rounded-lg border border-domain-danger/30 bg-domain-danger/10 px-3 py-2 text-xs text-domain-danger">
                        <AlertTriangle className="h-4 w-4 shrink-0" />
                        <span>Ошибка разбора JSON Schema: {activeItem.parsed.parseError}</span>
                      </div>
                    )}
                    <JsonViewer
                      title={`JSON Schema Draft 2020-12 · ${activeItem.entry.type}`}
                      data={activeItem.parsed.raw ?? activeItem.entry.schema}
                      maxHeightClass="max-h-[540px]"
                    />
                  </div>
                )}
              </div>
            </div>
          )}
        </div>
      )}
    </div>
  )
}

function SpecTabContent({ item }: { item: CatalogEntryItem }) {
  const { entry, parsed } = item
  const outputDoc = BLOCK_OUTPUT_DOCS[entry.type]

  return (
    <div className="space-y-5">
      {parsed.parseError && (
        <div className="flex items-center gap-2 rounded-lg border border-domain-danger/30 bg-domain-danger/10 px-3 py-2 text-xs text-domain-danger">
          <AlertTriangle className="h-4 w-4 shrink-0" />
          <span>Не удалось разобрать схему: {parsed.parseError}</span>
        </div>
      )}

      {/* Metadata fields */}
      <div className="space-y-2.5">
        <div className="flex items-center justify-between">
          <h3 className="text-xs font-semibold uppercase tracking-wider text-muted">
            Поля metadata
          </h3>
          <span className="font-mono text-[11px] text-muted tabular-nums">
            required: {parsed.requiredFields.length} / {parsed.fields.length}
          </span>
        </div>

        {parsed.conditionalHint && (
          <div className="rounded-lg border border-domain-ui/25 bg-domain-ui/10 px-3 py-2 text-xs text-foreground">
            {parsed.conditionalHint}
          </div>
        )}

        {parsed.fields.length === 0 ? (
          <div className="inset-well rounded-xl p-4 text-xs text-muted">
            В схеме не объявлены свойства <span className="font-mono">properties</span>.
          </div>
        ) : (
          <div className="space-y-2">
            {parsed.fields.map((field) => (
              <SchemaFieldCard key={field.name} field={field} />
            ))}
          </div>
        )}
      </div>

      {/* Outgoing transitions & result shape */}
      <Card>
        <CardHeader className="pb-2">
          <CardTitle className="flex items-center gap-2 text-xs font-semibold uppercase tracking-wider text-muted">
            <ArrowRight className="h-3.5 w-3.5 text-domain-scenario" />
            Исходящие переходы и результат
          </CardTitle>
        </CardHeader>
        <CardContent className="space-y-4 pt-1">
          <div className="space-y-2">
            <div className="text-[11px] font-medium text-secondary">Порты переходов графа</div>
            {parsed.transitionPorts.length === 0 ? (
              <p className="text-xs text-muted">
                В схеме не объявлены поля переходов между блоками.
              </p>
            ) : (
              <div className="space-y-1.5">
                {parsed.transitionPorts.map((port) => (
                  <div
                    key={port.port}
                    className="inset-well flex flex-wrap items-start justify-between gap-2 rounded-lg px-3 py-2"
                  >
                    <div className="min-w-0 space-y-0.5">
                      <div className="flex items-center gap-2">
                        <span className="font-mono text-xs font-semibold text-foreground">
                          {port.port}
                        </span>
                        <Badge
                          variant={port.required ? 'scenario' : 'default'}
                          className="px-2 py-0 text-[10px]"
                        >
                          {port.required ? 'required' : 'optional'}
                        </Badge>
                      </div>
                      {port.description && (
                        <p className="text-[11px] leading-relaxed text-muted">
                          {port.description}
                        </p>
                      )}
                    </div>
                  </div>
                ))}
              </div>
            )}
          </div>

          <div className="border-t border-border pt-3 space-y-2">
            <div className="text-[11px] font-medium text-secondary">
              Выходной объект <span className="font-mono text-foreground">result</span>
            </div>
            {outputDoc ? (
              <>
                <p className="text-xs leading-relaxed text-muted">{outputDoc.summary}</p>
                {outputDoc.fields.length > 0 && (
                  <div className="space-y-1.5">
                    {outputDoc.fields.map((rf) => (
                      <div
                        key={rf.path}
                        className="inset-well flex flex-wrap items-baseline justify-between gap-2 rounded-lg px-3 py-2"
                      >
                        <div className="flex items-center gap-2">
                          <span className="font-mono text-xs font-medium text-domain-analytics">
                            {rf.path}
                          </span>
                          <span className="rounded bg-elevated px-1.5 py-0.5 font-mono text-[10px] text-secondary">
                            {rf.type}
                          </span>
                        </div>
                        <span className="text-[11px] text-muted">{rf.description}</span>
                      </div>
                    ))}
                  </div>
                )}
              </>
            ) : (
              <p className="text-xs text-muted">
                Форма <span className="font-mono">result</span> для этого типа не документирована
                локально; обратитесь к контракту <span className="font-mono">s1-workflow-engine</span>.
              </p>
            )}
          </div>
        </CardContent>
      </Card>

      {/* { ref } cheat-sheet */}
      <Card>
        <CardHeader className="pb-2">
          <CardTitle className="flex items-center gap-2 text-xs font-semibold uppercase tracking-wider text-muted">
            <BookOpen className="h-3.5 w-3.5 text-domain-copilot" />
            Ссылки {'{ ref }'}
          </CardTitle>
        </CardHeader>
        <CardContent className="space-y-1.5 pt-1">
          {REF_CHEAT_SHEET.map((row) => (
            <div
              key={row.syntax}
              className="inset-well flex flex-col gap-1 rounded-lg px-3 py-2 sm:flex-row sm:items-center sm:justify-between"
            >
              <code className="font-mono text-[11px] font-medium text-domain-copilot">
                {`{ "ref": "${row.syntax}" }`}
              </code>
              <span className="text-[11px] text-muted sm:text-right">{row.description}</span>
            </div>
          ))}
        </CardContent>
      </Card>
    </div>
  )
}

function SchemaFieldCard({
  field,
  nested = false,
}: {
  field: ParsedSchemaField
  nested?: boolean
}) {
  return (
    <div
      className={cn(
        'rounded-xl border p-3.5',
        nested ? 'border-border bg-subtle/70' : 'inset-well',
      )}
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-1.5">
          <span className="font-mono text-xs font-semibold text-foreground">{field.name}</span>
          <Badge
            variant={field.required ? 'scenario' : 'default'}
            className="px-2 py-0 text-[10px]"
          >
            {field.required ? 'required' : 'optional'}
          </Badge>
          {field.writeOnly && (
            <Badge variant="platform" className="px-2 py-0 text-[10px]">
              <Lock className="h-2.5 w-2.5" />
              writeOnly · секрет
            </Badge>
          )}
          {field.isTransitionPort && (
            <Badge variant="ui" className="px-2 py-0 text-[10px]">
              <ArrowRight className="h-2.5 w-2.5" />
              переход
            </Badge>
          )}
          {field.acceptsRef && !field.writeOnly && (
            <Badge variant="copilot" className="px-2 py-0 text-[10px]">
              <KeyRound className="h-2.5 w-2.5" />
              поддерживает ref
            </Badge>
          )}
        </div>

        <span className="rounded-md border border-border bg-elevated px-2 py-0.5 font-mono text-[11px] text-secondary">
          {field.typeSignature}
        </span>
      </div>

      {field.description && (
        <p className="mt-1.5 text-xs leading-relaxed text-secondary">{field.description}</p>
      )}

      <FieldConstraints field={field} />

      {field.children && field.children.length > 0 && (
        <div className="mt-3 space-y-1.5 border-l-2 border-border-strong pl-3">
          <div className="font-mono text-[10px] uppercase tracking-wider text-muted">
            {field.childrenKind === 'array-items'
              ? `Поля элемента ${field.name}[]`
              : `Свойства объекта ${field.name}`}
          </div>
          {field.children.map((child) => (
            <SchemaFieldCard key={child.name} field={child} nested />
          ))}
        </div>
      )}
    </div>
  )
}

function FieldConstraints({ field }: { field: ParsedSchemaField }) {
  const pills: Array<{ key: string; label: string; title?: string }> = []

  if (field.hasDefault) {
    pills.push({
      key: 'default',
      label: `default: ${JSON.stringify(field.defaultValue)}`,
    })
  }
  if (field.constValue !== undefined) {
    pills.push({
      key: 'const',
      label: `const: ${JSON.stringify(field.constValue)}`,
    })
  }
  if (field.enumValues && field.enumValues.length > 0) {
    pills.push({
      key: 'enum',
      label: `enum: ${field.enumValues.map((v) => JSON.stringify(v)).join(' | ')}`,
    })
  }
  if (field.format) {
    pills.push({ key: 'format', label: `format: ${field.format}` })
  }
  if (field.minLength !== undefined) {
    pills.push({ key: 'minLength', label: `minLength: ${field.minLength}` })
  }
  if (field.maxLength !== undefined) {
    pills.push({ key: 'maxLength', label: `maxLength: ${field.maxLength}` })
  }
  if (field.minimum !== undefined) {
    pills.push({ key: 'minimum', label: `min: ${field.minimum}` })
  }
  if (field.minItems !== undefined) {
    pills.push({ key: 'minItems', label: `minItems: ${field.minItems}` })
  }
  if (field.minProperties !== undefined) {
    pills.push({ key: 'minProperties', label: `minProps: ${field.minProperties}` })
  }
  if (field.maxProperties !== undefined) {
    pills.push({ key: 'maxProperties', label: `maxProps: ${field.maxProperties}` })
  }
  if (field.uniqueItems) {
    pills.push({ key: 'uniqueItems', label: 'uniqueItems' })
  }
  if (field.pattern) {
    pills.push({
      key: 'pattern',
      label: `pattern: ${field.pattern.length > 42 ? `${field.pattern.slice(0, 39)}...` : field.pattern}`,
      title: field.pattern,
    })
  }

  if (pills.length === 0) return null

  return (
    <div className="mt-2 flex flex-wrap items-center gap-1.5">
      {pills.map((pill) => (
        <span
          key={pill.key}
          title={pill.title}
          className="rounded-md border border-border bg-surface px-1.5 py-0.5 font-mono text-[10px] text-muted"
        >
          {pill.label}
        </span>
      ))}
    </div>
  )
}
