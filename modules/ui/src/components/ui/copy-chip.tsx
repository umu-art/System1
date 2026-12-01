import { Check, Copy } from 'lucide-react'
import { useState } from 'react'
import { cn, shortUuid } from '@/lib/utils'

export function CopyChip({
  value,
  label,
  full = false,
  className,
}: {
  value: string
  label?: string
  full?: boolean
  className?: string
}) {
  const [copied, setCopied] = useState(false)

  const handleCopy = async (e: React.MouseEvent) => {
    e.stopPropagation()
    try {
      await navigator.clipboard.writeText(value)
      setCopied(true)
      setTimeout(() => setCopied(false), 1400)
    } catch {
      // ignore clipboard errors
    }
  }

  return (
    <button
      type="button"
      onClick={(e) => void handleCopy(e)}
      title={`Скопировать: ${value}`}
      className={cn(
        'inline-flex items-center gap-1.5 rounded-md border border-border bg-subtle px-2 py-0.5 font-mono text-[11px] text-muted transition-colors hover:border-border-strong hover:text-foreground cursor-pointer',
        className,
      )}
    >
      {copied ? (
        <Check className="h-3 w-3 shrink-0 text-domain-analytics" />
      ) : (
        <Copy className="h-3 w-3 shrink-0" />
      )}
      <span className="truncate">{label ?? (full ? value : shortUuid(value))}</span>
    </button>
  )
}
