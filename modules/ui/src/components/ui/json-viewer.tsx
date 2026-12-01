import { Check, Copy } from 'lucide-react'
import { useState } from 'react'
import { cn } from '@/lib/utils'

export function JsonViewer({
  data,
  title,
  className,
}: {
  data: unknown
  title?: string
  className?: string
}) {
  const [copied, setCopied] = useState(false)
  const text = JSON.stringify(data, null, 2)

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
    <div className={cn('overflow-hidden rounded-xl border border-border bg-subtle', className)}>
      <div className="flex items-center justify-between border-b border-border px-3 py-2">
        <span className="font-mono text-[11px] text-muted">{title || 'JSON'}</span>
        <button
          type="button"
          onClick={handleCopy}
          className="inline-flex items-center gap-1 rounded-md px-2 py-0.5 font-mono text-[11px] text-secondary transition-colors hover:bg-elevated hover:text-foreground cursor-pointer"
        >
          {copied ? <Check className="h-3 w-3 text-domain-analytics" /> : <Copy className="h-3 w-3" />}
          {copied ? 'Скопировано' : 'Копировать'}
        </button>
      </div>
      <pre className="max-h-72 overflow-auto p-3 font-mono text-[11px] leading-relaxed text-secondary">
        {text}
      </pre>
    </div>
  )
}
