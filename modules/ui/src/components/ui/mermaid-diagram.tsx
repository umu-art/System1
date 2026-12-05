import { renderMermaidSVG } from 'beautiful-mermaid'
import { Check, Code2, Copy, Maximize2, ZoomIn, ZoomOut } from 'lucide-react'
import { useEffect, useMemo, useRef, useState, type MouseEvent, type ReactNode } from 'react'
import { cn } from '@/lib/utils'

export type MermaidDirection = 'TD' | 'LR'

export interface MermaidDiagramProps {
  code: string
  direction?: MermaidDirection
  onDirectionChange?: (dir: MermaidDirection) => void
  onNodeClick?: (nodeId: string) => void
  compact?: boolean
  minHeightClass?: string
  maxHeightClass?: string
  toolbarExtra?: ReactNode
  className?: string
  title?: string
}

export function MermaidDiagram({
  code,
  direction,
  onDirectionChange,
  onNodeClick,
  compact = false,
  minHeightClass = 'min-h-[240px]',
  maxHeightClass = 'max-h-[560px]',
  toolbarExtra,
  className,
  title,
}: MermaidDiagramProps) {
  const [zoom, setZoom] = useState(1)
  const [showCode, setShowCode] = useState(false)
  const [copied, setCopied] = useState(false)

  const { svg, error } = useMemo(() => {
    try {
      const rendered = renderMermaidSVG(code, {
        bg: 'var(--bg-canvas)',
        fg: 'var(--text-primary)',
        line: 'var(--border-strong)',
        accent: 'var(--domain-scenario)',
        muted: 'var(--text-muted)',
        surface: 'var(--bg-surface)',
        border: 'var(--border-strong)',
        font: 'Inter Variable, Inter, -apple-system, BlinkMacSystemFont, sans-serif',
        padding: compact ? 18 : 28,
        nodeSpacing: compact ? 22 : 28,
        layerSpacing: compact ? 36 : 46,
        transparent: true,
      })
      return { svg: rendered, error: null }
    } catch (err) {
      return {
        svg: null,
        error: err instanceof Error ? err.message : 'Ошибка рендера Mermaid',
      }
    }
  }, [code, compact])

  const handleCopy = async () => {
    try {
      await navigator.clipboard.writeText(code)
      setCopied(true)
      setTimeout(() => setCopied(false), 1500)
    } catch {
      // ignore clipboard errors
    }
  }

  const viewport = useRef<HTMLDivElement>(null)
  useEffect(() => {
    if (!onNodeClick) return
    for (const node of viewport.current?.querySelectorAll('g.node[data-id]') ?? []) {
      node.setAttribute('tabindex', '0')
      node.setAttribute('role', 'button')
      node.setAttribute('aria-label', node.textContent ?? '')
    }
  }, [svg, showCode, onNodeClick])

  const handleSvgClick = (e: MouseEvent<HTMLDivElement>) => {
    if (!onNodeClick) return
    const target = e.target as Element | null
    const nodeGroup = target?.closest('g.node')
    const nodeId = nodeGroup?.getAttribute('data-id')
    if (nodeId) {
      onNodeClick(nodeId)
    }
  }

  return (
    <div
      className={cn(
        'flex flex-col overflow-hidden rounded-xl border border-border bg-subtle/40',
        className,
      )}
    >
      <div className="flex flex-wrap items-center justify-between gap-2 border-b border-border bg-sidebar/80 px-3 py-2">
        <div className="flex flex-wrap items-center gap-1.5">
          {title && (
            <span className="mr-1 font-mono text-[10px] uppercase tracking-wider text-muted">
              {title}
            </span>
          )}
          {direction && onDirectionChange && (
            <div className="inline-flex items-center rounded-lg border border-border bg-surface p-0.5">
              {(['TD', 'LR'] as const).map((dir) => (
                <button
                  key={dir}
                  type="button"
                  onClick={() => onDirectionChange(dir)}
                  className={cn(
                    'rounded-md px-2 py-0.5 font-mono text-[10px] font-medium transition-colors cursor-pointer',
                    direction === dir
                      ? 'bg-inverted text-inverted-foreground'
                      : 'text-muted hover:text-foreground',
                  )}
                >
                  {dir === 'TD' ? '↕ TD' : '↔ LR'}
                </button>
              ))}
            </div>
          )}
          {toolbarExtra}
        </div>

        <div className="flex items-center gap-1">
          {!showCode && (
            <div className="inline-flex items-center rounded-lg border border-border bg-surface p-0.5">
              <button
                type="button"
                title="Уменьшить"
                onClick={() => setZoom((z) => Math.max(0.55, Number((z - 0.15).toFixed(2))))}
                className="rounded p-1 text-muted transition-colors hover:bg-elevated hover:text-foreground cursor-pointer"
              >
                <ZoomOut className="h-3 w-3" />
              </button>
              <button
                type="button"
                title="Сбросить масштаб"
                onClick={() => setZoom(1)}
                className="px-1.5 font-mono text-[10px] text-secondary tabular-nums hover:text-foreground cursor-pointer"
              >
                {Math.round(zoom * 100)}%
              </button>
              <button
                type="button"
                title="Увеличить"
                onClick={() => setZoom((z) => Math.min(1.9, Number((z + 0.15).toFixed(2))))}
                className="rounded p-1 text-muted transition-colors hover:bg-elevated hover:text-foreground cursor-pointer"
              >
                <ZoomIn className="h-3 w-3" />
              </button>
              {zoom !== 1 && (
                <button
                  type="button"
                  title="100%"
                  onClick={() => setZoom(1)}
                  className="rounded p-1 text-muted transition-colors hover:bg-elevated hover:text-foreground cursor-pointer"
                >
                  <Maximize2 className="h-3 w-3" />
                </button>
              )}
            </div>
          )}

          <button
            type="button"
            onClick={() => setShowCode((v) => !v)}
            title={showCode ? 'Показать диаграмму' : 'Показать код Mermaid'}
            className={cn(
              'inline-flex items-center gap-1 rounded-lg border px-2 py-1 font-mono text-[10px] font-medium transition-colors cursor-pointer',
              showCode
                ? 'border-border-strong bg-inverted text-inverted-foreground'
                : 'border-border bg-surface text-secondary hover:border-border-strong hover:text-foreground',
            )}
          >
            <Code2 className="h-3 w-3" />
            <span>Mermaid</span>
          </button>

          <button
            type="button"
            onClick={() => void handleCopy()}
            title="Скопировать Mermaid-код"
            className="inline-flex items-center gap-1 rounded-lg border border-border bg-surface px-2 py-1 font-mono text-[10px] font-medium text-secondary transition-colors hover:border-border-strong hover:text-foreground cursor-pointer"
          >
            {copied ? (
              <Check className="h-3 w-3 text-domain-analytics" />
            ) : (
              <Copy className="h-3 w-3" />
            )}
            <span>{copied ? 'Скопировано' : 'Копировать'}</span>
          </button>
        </div>
      </div>

      {showCode ? (
        <pre
          className={cn(
            'overflow-auto bg-well p-4 font-mono text-[11px] leading-relaxed text-secondary',
            minHeightClass,
            maxHeightClass,
          )}
        >
          {code}
        </pre>
      ) : error ? (
        <div className="p-4 text-xs text-domain-danger">
          <p className="font-medium">Не удалось построить диаграмму Mermaid</p>
          <p className="mt-1 font-mono text-[11px] opacity-85">{error}</p>
        </div>
      ) : (
        <div
          ref={viewport}
          onClick={handleSvgClick}
          onKeyDown={event => {
            if (!onNodeClick || (event.key !== 'Enter' && event.key !== ' ')) return
            const id = (event.target as Element).closest('g.node')?.getAttribute('data-id')
            if (id) { event.preventDefault(); onNodeClick(id) }
          }}
          className={cn(
            'bg-dot-grid relative overflow-auto p-3',
            minHeightClass,
            maxHeightClass,
            onNodeClick &&
              '[&_g.node]:cursor-pointer [&_g.node]:transition-opacity [&_g.node:hover]:opacity-85',
          )}
        >
          <div
            style={{
              transform: `scale(${zoom})`,
              transformOrigin: 'top left',
              width: zoom > 1 ? `${Math.round(zoom * 100)}%` : '100%',
            }}
            className="flex min-w-fit items-start justify-center [&_svg]:max-w-none"
            dangerouslySetInnerHTML={{ __html: svg ?? '' }}
          />
        </div>
      )}
    </div>
  )
}
