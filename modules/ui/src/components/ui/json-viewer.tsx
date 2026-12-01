import { Check, Copy } from 'lucide-react'
import { useMemo, useState, type ReactNode } from 'react'
import { cn } from '@/lib/utils'

const JSON_TOKEN_REGEX =
  /("(?:\\u[\da-fA-F]{4}|\\[^u]|[^\\"])*"(?:\s*:)?|\b(?:true|false|null)\b|-?\d+(?:\.\d*)?(?:[eE][+-]?\d+)?)/g

function highlightJson(text: string): ReactNode[] {
  const parts: ReactNode[] = []
  let lastIndex = 0
  let match: RegExpExecArray | null

  JSON_TOKEN_REGEX.lastIndex = 0
  while ((match = JSON_TOKEN_REGEX.exec(text)) !== null) {
    if (match.index > lastIndex) {
      parts.push(text.slice(lastIndex, match.index))
    }
    const token = match[0]
    let cls = 'text-domain-scenario'
    if (token.startsWith('"')) {
      cls = token.endsWith(':')
        ? 'text-foreground font-medium'
        : 'text-domain-analytics'
    } else if (token === 'true' || token === 'false') {
      cls = 'text-domain-copilot'
    } else if (token === 'null') {
      cls = 'text-muted italic'
    } else {
      cls = 'text-domain-ui'
    }

    parts.push(
      <span key={`${match.index}-${token.length}`} className={cls}>
        {token}
      </span>,
    )
    lastIndex = match.index + token.length
  }

  if (lastIndex < text.length) {
    parts.push(text.slice(lastIndex))
  }
  return parts
}

export function JsonViewer({
  data,
  title,
  maxHeightClass = 'max-h-80',
  className,
}: {
  data: unknown
  title?: string
  maxHeightClass?: string
  className?: string
}) {
  const [copied, setCopied] = useState(false)
  const text = useMemo(() => JSON.stringify(data, null, 2) ?? 'undefined', [data])
  const highlighted = useMemo(() => highlightJson(text), [text])

  const handleCopy = async () => {
    try {
      await navigator.clipboard.writeText(text)
      setCopied(true)
      setTimeout(() => setCopied(false), 1600)
    } catch {
      // ignore clipboard errors
    }
  }

  return (
    <div className={cn('inset-well overflow-hidden rounded-xl', className)}>
      <div className="flex items-center justify-between border-b border-border bg-subtle/60 px-3 py-2">
        <span className="font-mono text-[11px] font-medium text-muted">{title || 'JSON'}</span>
        <button
          type="button"
          onClick={() => void handleCopy()}
          className="inline-flex items-center gap-1 rounded-md px-2 py-0.5 font-mono text-[11px] text-secondary transition-colors hover:bg-elevated hover:text-foreground cursor-pointer"
        >
          {copied ? (
            <Check className="h-3 w-3 text-domain-analytics" />
          ) : (
            <Copy className="h-3 w-3" />
          )}
          {copied ? 'Скопировано' : 'Копировать'}
        </button>
      </div>
      <pre
        className={cn(
          'overflow-auto p-3.5 font-mono text-[11px] leading-relaxed text-secondary',
          maxHeightClass,
        )}
      >
        {highlighted}
      </pre>
    </div>
  )
}
