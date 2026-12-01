import { AlertTriangle, ChevronDown, ChevronUp, Terminal, Trash2 } from 'lucide-react'
import { AnimatePresence, motion } from 'motion/react'
import { useState } from 'react'
import { Badge, JsonViewer } from '@/components/ui'
import { useDebugLog } from '@/lib/debug-log'
import { cn, formatTime } from '@/lib/utils'

export function DebugLogDrawer() {
  const { logs, open, selectedId, errorCount, setOpen, setSelectedId, clear } = useDebugLog()
  const [onlyErrors, setOnlyErrors] = useState(false)

  const filtered = onlyErrors ? logs.filter((l) => !l.ok) : logs
  const selected = logs.find((l) => l.id === selectedId) ?? filtered[0] ?? null
  const latest = logs[0]

  return (
    <div className="shrink-0 border-t border-border bg-sidebar">
      {/* Compact bottom status bar */}
      <div className="flex h-9 items-center justify-between gap-3 overflow-hidden px-4 text-xs">
        <button
          type="button"
          onClick={() => setOpen(!open)}
          className="flex min-w-0 items-center gap-2 whitespace-nowrap text-secondary transition-colors hover:text-foreground cursor-pointer"
        >
          <Terminal className="h-3.5 w-3.5 text-muted" />
          <span className="font-mono text-[11px] font-medium text-foreground">API Debug Log</span>
          <span className="font-mono text-[11px] text-muted tabular-nums">{logs.length}</span>
          {errorCount > 0 && (
            <Badge variant="danger" className="gap-1 py-0 text-[10px]">
              <AlertTriangle className="h-2.5 w-2.5" />
              {errorCount} err
            </Badge>
          )}
          {latest && (
            <span className="hidden items-center gap-1.5 font-mono text-[11px] text-muted md:inline-flex">
              <span>·</span>
              <span className={latest.ok ? 'text-domain-analytics' : 'text-domain-danger'}>
                {latest.status || 'NET'}
              </span>
              <span className="max-w-[280px] truncate">
                {latest.method} {latest.path}
              </span>
              <span className="tabular-nums">{latest.latencyMs}ms</span>
            </span>
          )}
        </button>

        <div className="flex items-center gap-2">
          {open && logs.length > 0 && (
            <>
              <button
                type="button"
                onClick={() => setOnlyErrors((v) => !v)}
                className={cn(
                  'rounded-md px-2 py-0.5 font-mono text-[11px] transition-colors cursor-pointer',
                  onlyErrors
                    ? 'bg-domain-danger/15 text-domain-danger'
                    : 'text-muted hover:bg-elevated hover:text-foreground',
                )}
              >
                Только ошибки ({errorCount})
              </button>
              <button
                type="button"
                onClick={clear}
                title="Очистить лог"
                className="rounded-md p-1 text-muted transition-colors hover:bg-elevated hover:text-foreground cursor-pointer"
              >
                <Trash2 className="h-3.5 w-3.5" />
              </button>
            </>
          )}
          <button
            type="button"
            onClick={() => setOpen(!open)}
            className="rounded-md p-1 text-muted transition-colors hover:bg-elevated hover:text-foreground cursor-pointer"
          >
            {open ? <ChevronDown className="h-4 w-4" /> : <ChevronUp className="h-4 w-4" />}
          </button>
        </div>
      </div>

      {/* Expandable drawer */}
      <AnimatePresence initial={false}>
        {open && (
          <motion.div
            initial={{ height: 0, opacity: 0 }}
            animate={{ height: 260, opacity: 1 }}
            exit={{ height: 0, opacity: 0 }}
            transition={{ duration: 0.2, ease: [0.22, 1, 0.36, 1] }}
            className="overflow-hidden border-t border-border bg-background"
          >
            <div className="grid h-[260px] grid-cols-1 md:grid-cols-12">
              {/* Requests list */}
              <div className="overflow-y-auto border-r border-border md:col-span-7">
                {filtered.length === 0 ? (
                  <div className="flex h-full items-center justify-center text-xs text-muted">
                    {onlyErrors ? 'Ошибок нет' : 'Запросов пока не было'}
                  </div>
                ) : (
                  <div className="divide-y divide-border">
                    {filtered.map((entry) => {
                      const active = selected?.id === entry.id
                      return (
                        <button
                          key={entry.id}
                          type="button"
                          onClick={() => setSelectedId(entry.id)}
                          className={cn(
                            'flex w-full items-center gap-3 px-4 py-2 text-left font-mono text-[11px] transition-colors cursor-pointer',
                            active ? 'bg-elevated text-foreground' : 'text-secondary hover:bg-subtle',
                          )}
                        >
                          <span className="w-11 shrink-0 text-muted tabular-nums">
                            {formatTime(entry.timestamp)}
                          </span>
                          <span
                            className={cn(
                              'w-10 shrink-0 font-semibold',
                              entry.ok ? 'text-domain-analytics' : 'text-domain-danger',
                            )}
                          >
                            {entry.status || 'NET'}
                          </span>
                          <span className="w-12 shrink-0 text-foreground">{entry.method}</span>
                          <span className="min-w-0 flex-1 truncate">{entry.path}</span>
                          <span className="shrink-0 text-muted tabular-nums">
                            {entry.latencyMs}ms
                          </span>
                        </button>
                      )
                    })}
                  </div>
                )}
              </div>

              {/* Request/Response inspector */}
              <div className="hidden overflow-y-auto p-3 md:col-span-5 md:block">
                {selected ? (
                  <div className="space-y-2.5">
                    <div className="flex items-center justify-between gap-2 font-mono text-[11px]">
                      <span className="truncate font-medium text-foreground">
                        {selected.method} {selected.path}
                      </span>
                      <Badge variant={selected.ok ? 'analytics' : 'danger'}>
                        {selected.status || 'NET'} · {selected.latencyMs}ms
                      </Badge>
                    </div>
                    {selected.requestBody !== undefined && (
                      <JsonViewer title="Request Body" data={selected.requestBody} />
                    )}
                    <JsonViewer
                      title={selected.ok ? 'Response' : 'Error Response'}
                      data={selected.responseBody ?? { error: selected.errorMessage || 'Empty' }}
                    />
                  </div>
                ) : (
                  <div className="flex h-full items-center justify-center text-xs text-muted">
                    Выберите запрос для просмотра деталей
                  </div>
                )}
              </div>
            </div>
          </motion.div>
        )}
      </AnimatePresence>
    </div>
  )
}
