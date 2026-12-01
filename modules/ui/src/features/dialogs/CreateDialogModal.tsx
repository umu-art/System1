import type { FormEvent } from 'react'
import type { ServiceClientDto } from 's1-ui-api'
import { Button, Input, Label, Modal } from '@/components/ui'
import { shortUuid } from '@/lib/utils'

export function CreateDialogModal({
  open,
  onOpenChange,
  serviceName,
  clients,
  clientId,
  onClientIdChange,
  manualUuidMode,
  onToggleManualMode,
  pending,
  onSubmit,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  serviceName: string
  clients: ServiceClientDto[]
  clientId: string
  onClientIdChange: (id: string) => void
  manualUuidMode: boolean
  onToggleManualMode: () => void
  pending: boolean
  onSubmit: (e: FormEvent) => void
}) {
  return (
    <Modal
      open={open}
      onOpenChange={onOpenChange}
      title="Создать диалог"
      description={`Сервис: ${serviceName}`}
    >
      <form onSubmit={onSubmit} className="space-y-4">
        {clients.length > 0 && (
          <div className="flex items-center justify-between text-xs">
            <Label>Клиент</Label>
            <button
              type="button"
              onClick={onToggleManualMode}
              className="font-mono text-[11px] text-muted hover:text-foreground cursor-pointer"
            >
              {manualUuidMode ? 'Выбрать из списка' : 'Ввести UUID вручную'}
            </button>
          </div>
        )}

        {!manualUuidMode && clients.length > 0 ? (
          <select
            required
            value={clientId}
            onChange={(e) => onClientIdChange(e.target.value)}
            className="flex h-9 w-full rounded-lg border border-border-strong bg-background px-3 text-sm text-foreground focus:outline-none"
          >
            {clients.map((c) => (
              <option key={c.clientId} value={c.clientId}>
                {c.displayName} {c.phone ? `(${c.phone})` : `· ${shortUuid(c.clientId)}`}
              </option>
            ))}
          </select>
        ) : (
          <div className="space-y-1.5">
            {clients.length === 0 && <Label>Client UUID</Label>}
            <Input
              required
              value={clientId}
              onChange={(e) => onClientIdChange(e.target.value)}
              placeholder="Вставьте UUID клиента"
            />
          </div>
        )}

        <div className="flex justify-end gap-2 pt-2">
          <Button type="button" variant="ghost" onClick={() => onOpenChange(false)}>
            Отмена
          </Button>
          <Button type="submit" disabled={!clientId.trim() || pending}>
            Создать
          </Button>
        </div>
      </form>
    </Modal>
  )
}
