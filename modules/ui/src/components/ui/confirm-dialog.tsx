import { AlertTriangle } from 'lucide-react'
import { Button } from './button'
import { Modal } from './modal'

export interface ConfirmDialogProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  title: string
  description: string
  confirmLabel?: string
  cancelLabel?: string
  pending?: boolean
  onConfirm: () => void
}

/**
 * Диалог подтверждения необратимых или каскадных операций.
 */
export function ConfirmDialog({
  open,
  onOpenChange,
  title,
  description,
  confirmLabel = 'Удалить',
  cancelLabel = 'Отмена',
  pending = false,
  onConfirm,
}: ConfirmDialogProps) {
  return (
    <Modal open={open} onOpenChange={onOpenChange} title={title} className="max-w-md">
      <div className="space-y-4">
        <div className="flex items-start gap-3 rounded-xl border border-domain-danger/25 bg-domain-danger/8 p-3.5 text-xs leading-relaxed text-secondary">
          <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0 text-domain-danger" />
          <p>{description}</p>
        </div>
        <div className="flex justify-end gap-2">
          <Button
            type="button"
            variant="ghost"
            size="sm"
            disabled={pending}
            onClick={() => onOpenChange(false)}
          >
            {cancelLabel}
          </Button>
          <Button
            type="button"
            variant="danger"
            size="sm"
            disabled={pending}
            onClick={onConfirm}
          >
            {pending ? 'Выполнение…' : confirmLabel}
          </Button>
        </div>
      </div>
    </Modal>
  )
}
