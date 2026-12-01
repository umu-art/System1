import { AlertTriangle, ChevronDown, ChevronUp, Search, Terminal, Trash2 } from 'lucide-react'
import { AnimatePresence, motion } from 'motion/react'
import { useState } from 'react'
import { Badge, JsonViewer, SegmentedTabs } from '@/components/ui'
import { useDebugLog } from '@/lib/debug-log'
import { cn, formatTime } from '@/lib/utils'

type MethodFilter = 'ALL' | 'GET' | 'POST' | 'PUT' | 'DELETE'
type InspectorPayloadTab = 'response' | 'request'

const METHODS: MethodFilter[] = ['ALL', 'GET', 'POST', 'PUT', 'DELETE']

export function DebugLogDrawer() {
  const { logs, open, selectedId, errorCount, setOpen, setSelectedId, clear } = useDebugLog()
  const [onlyErrors, setOnlyErrors] = useState(false)
  const [methodFilter, setMethodFilter] = useState<MethodFilter>('ALL')
  const [search, setSearch] = useState('')
  const [payloadTab, setPayloadTab] = useState<InspectorPayloadTab>('response')

  const q = search.trim().toLowerCase()
  const filtered = logs.filter((entry) => {
    if (onlyErrors && entry.ok) return false
    if (methodFilter !== 'ALL' && entry.method !== methodFilter) return false
    if (q && !entry.path.toLowerCase().includes(q) && !String(entry.status).includes(q)) {
      return false
    }
    return true
  })

  const selected = logs.find((l) => l.id === selectedId) ?? filtered[0] ?? null
  const latest = logs[0]
  const maxLatency = Math.max(100, ...filtered.map((l) => l.latencyMs))

  return (
    <div className="shrink-0 border-t border-border bg-sidebar">
      <div className="flex h-9 items-center justify-between gap-3 overflow-hidden px-4 text-xs">
        <button
          type="button"
          onClick={() => setOpen(!open)}
          className="flex min-w-0 flex-1 items-center gap-2 overflow-hidden whitespace-nowrap text-secondary transition-colors hover:text-foreground cursor-pointer"
        >
          <Terminal className="h-3.5 w-3.5 shrink-0 text-muted" />
          <span className="shrink-0 font-mono text-[11px] font-medium text-foreground">
            API Debug Log
          </span>
          <span className="shrink-0 rounded bg-elevated px-1.5 py-0.5 font-mono text-[10px] text-muted tabular-nums">
            {logs.length}
          </span>
          {errorCount > 0 && (
            <Badge variant="danger" className="shrink-0 gap-1 py-0 text-[10px]">
              <AlertTriangle className="h-2.5 w-2.5" />
              {errorCount} err
            </Badge>
          )}
          {latest && (
            <span className="hidden min-w-0 flex-1 items-center gap-1.5 font-mono text-[11px] text-muted md:flex">
              <span className="shrink-0">·</span>
              <span
                className={cn(
                  'shrink-0',
                  latest.ok ? 'text-domain-analytics' : 'text-domain-danger',
                )}
              >
                {latest.status || 'NET'}
              </span>
              <span className="min-w-0 truncate text-secondary">
                {latest.method} {latest.path}
              </span>
              <span className="shrink-0 tabular-nums">{latest.latencyMs}ms</span>
            </span>
          )}
        </button>

        <div className="flex shrink-0 items-center gap-2">
          <button
            type="button"
            onClick={() => setOpen(!open)}
            className="rounded-md p-1 text-muted transition-colors hover:bg-elevated hover:text-foreground cursor-pointer"
            title={open ? 'Свернуть панель логов' : 'Развернуть панель логов'}
          >
            {open ? <ChevronDown className="h-4 w-4" /> : <ChevronUp className="h-4 w-4" />}
          </button>
        </div>
      </div>

      <AnimatePresence initial={false}>
        {open && (
          <motion.div
            initial={{ height: 0, opacity: 0 }}
            animate={{ height: 300, opacity: 1 }}
            exit={{ height: 0, opacity: 0 }}
            transition={{ duration: 0.2, ease: [0.22, 1, 0.36, 1] }}
            className="overflow-hidden border-t border-border bg-background"
          >
            <div className="flex h-[300px] flex-col">
              <div className="flex flex-wrap items-center justify-between gap-2 border-b border-border bg-subtle/70 px-3 py-1.5">
                <div className="flex flex-wrap items-center gap-1">
                  {METHODS.map((m) => (
                    <button
                      key={m}
                      type="button"
                      onClick={() => setMethodFilter(m)}
                      className={cn(
                        'rounded-md px-2 py-0.5 font-mono text-[10px] font-medium transition-colors cursor-pointer',
                        methodFilter === m
                          ? 'bg-inverted text-inverted-foreground'
                          : 'text-muted hover:bg-elevated hover:text-foreground',
                      )}
                    >
                      {m}
                    </button>
                  ))}
                  <div className="mx-1 h-3.5 w-px bg-border" />
                  <button
                    type="button"
                    onClick={() => setOnlyErrors((v) => !v)}
                    className={cn(
                      'rounded-md px-2 py-0.5 font-mono text-[10px] font-medium transition-colors cursor-pointer',
                      onlyErrors
                        ? 'bg-domain-danger/15 text-domain-danger'
                        : 'text-muted hover:bg-elevated hover:text-foreground',
                    )}
                  >
                    Ошибки ({errorCount})
                  </button>
                </div>

                <div className="flex items-center gap-2">
                  <div className="relative">
                    <Search className="pointer-events-none absolute left-2 top-1.5 h-3 w-3 text-muted" />
                    <input
                      value={search}
                      onChange={(e) => setSearch(e.target.value)}
                      placeholder="Фильтр по пути…"
                      className="h-6 w-44 rounded-md border border-border-strong bg-surface pl-6 pr-2 font-mono text-[11px] text-foreground placeholder:text-muted/70 focus:border-foreground/40 focus:outline-none"
                    />
                  </div>
                  {logs.length > 0 && (
                    <button
                      type="button"
                      onClick={clear}
                      title="Очистить лог"
                      className="rounded-md p-1 text-muted transition-colors hover:bg-elevated hover:text-foreground cursor-pointer"
                    >
                      <Trash2 className="h-3.5 w-3.5" />
                    </button>
                  )}
                </div>
              </div>

              <div className="grid min-h-0 flex-1 grid-cols-1 md:grid-cols-12">
                <div className="overflow-y-auto border-r border-border md:col-span-7">
                  {filtered.length === 0 ? (
                    <div className="flex h-full items-center justify-center text-xs text-muted">
                      {logs.length === 0 ? 'Запросов пока не было' : 'Нет записей по фильтру'}
                    </div>
                  ) : (
                    <div className="divide-y divide-border">
                      {filtered.map((entry) => {
                        const active = selected?.id === entry.id
                        const barWidth = Math.min(
                          100,
                          Math.max(8, Math.round((entry.latencyMs / maxLatency) * 100)),
                        )
                        return (
                          <button
                            key={entry.id}
                            type="button"
                            onClick={() => setSelectedId(entry.id)}
                            title={`${entry.method} ${entry.path}`}
                            className={cn(
                              'flex w-full items-center gap-2 px-3 py-2 text-left font-mono text-[11px] transition-colors cursor-pointer',
                              active ? 'bg-elevated text-foreground' : 'text-secondary hover:bg-subtle',
                            )}
                          >
                            <span className="hidden w-10 shrink-0 text-muted tabular-nums lg:inline">
                              {formatTime(entry.timestamp)}
                            </span>
                            <span
                              className={cn(
                                'w-7 shrink-0 font-semibold tabular-nums',
                                entry.ok ? 'text-domain-analytics' : 'text-domain-danger',
                              )}
                            >
                              {entry.status || 'NET'}
                            </span>
                            <span className="w-11 shrink-0 text-foreground">{entry.method}</span>
                            <span className="min-w-0 flex-1 truncate">{entry.path}</span>
                            <span className="hidden w-12 shrink-0 items-center gap-1 xl:flex">
                              <span className="h-1 flex-1 overflow-hidden rounded-full bg-subtle">
                                <span
                                  className={cn(
                                    'block h-full rounded-full',
                                    entry.ok ? 'bg-domain-analytics/70' : 'bg-domain-danger',
                                  )}
                                  style={{ width: `${barWidth}%` }}
                                />
                              </span>
                            </span>
                            <span className="shrink-0 text-right text-muted tabular-nums">
                              {entry.latencyMs}ms
                            </span>
                          </button>
                        )
                      })}
                    </div>
                  )}
                </div>

                <div className="hidden min-h-0 flex-col overflow-y-auto p-3 md:col-span-5 md:flex">
                  {selected ? (
                    <div className="space-y-2.5">
                      <div className="flex items-center justify-between gap-2 font-mono text-[11px]">
                        <span className="truncate font-medium text-foreground">
                          {selected.method} {selected.path}
                        </span>
                        <Badge variant={selected.ok ? 'analytics' : 'danger'} className="shrink-0">
                          {selected.status || 'NET'} · {selected.latencyMs}ms
                        </Badge>
                      </div>

                      {selected.requestBody !== undefined && (
                        <SegmentedTabs
                          layoutId="debug-payload-tab"
                          value={payloadTab}
                          onChange={setPayloadTab}
                          options={[
                            { value: 'response', label: selected.ok ? 'Response' : 'Error' },
                            { value: 'request', label: 'Request' },
                          ]}
                        />
                      )}

                      {payloadTab === 'request' && selected.requestBody !== undefined ? (
                        <JsonViewer
                          title="Request Body"
                          data={selected.requestBody}
                          maxHeightClass="max-h-44"
                        />
                      ) : (
                        <JsonViewer
                          title={selected.ok ? 'Response' : 'Error Response'}
                          data={selected.responseBody ?? { error: selected.errorMessage || 'Empty' }}
                          maxHeightClass="max-h-44"
                        />
                      )}
                    </div>
                  ) : (
                    <div className="flex h-full items-center justify-center text-xs text-muted">
                      Выберите запрос для просмотра деталей
                    </div>
                  )}
                </div>
              </div>
            </div>
          </motion.div>
        )}
      </AnimatePresence>
    </div>
  )
}
