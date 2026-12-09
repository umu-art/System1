import { useState, type FormEvent } from 'react'
import { Button, Input, Label } from '@/components/ui'
import { SalesSettings } from '@/features/services/SalesSettings'
import type { CopilotConfiguration, CopilotSessionSnapshot } from '@/lib/api'

export type SaveCopilotConfiguration = (
  workflowIndex: number, buildId: string, blockId: string, values: Record<string, string>,
) => Promise<void>

const fieldLabels: Record<string, string> = {
  shopId: 'ID магазина ЮKassa',
  returnUrl: 'Адрес возврата после оплаты',
  secretKey: 'Секретный ключ ЮKassa',
  model: 'Идентификатор модели',
}
const integrationLabels: Record<string, string> = {
  http: 'HTTP API', create_invoice: 'ЮKassa', generate_audio: 'Генерация аудио', generate_video: 'Генерация видео',
}

function SettingsForm({
  block, disabled, save,
}: {
  block: CopilotConfiguration['blocks'][number]
  disabled: boolean
  save: (values: Record<string, string>) => Promise<void>
}) {
  const [feedback, setFeedback] = useState('')
  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const form = event.currentTarget
    const values: Record<string, string> = {}
    for (const [key, value] of new FormData(form)) {
      if (typeof value === 'string' && value.trim()) values[key] = value.trim()
    }
    if (!Object.keys(values).length) {
      setFeedback('Введите хотя бы один параметр.')
      return
    }
    setFeedback('')
    try {
      await save(values)
      for (const field of form.querySelectorAll<HTMLInputElement>('input[type=password]')) field.value = ''
      setFeedback('Настройки сохранены.')
    } catch (error) {
      setFeedback(error instanceof Error ? error.message : 'Не удалось сохранить настройки.')
    }
  }

  return (
    <form className="space-y-2 rounded-lg border border-border p-3" onSubmit={(event) => void submit(event)}>
      <p className="text-xs font-medium">{integrationLabels[block.block_type] ?? block.block_type}</p>
      {block.fields.map((field) => (
        <Label key={field.name} className="block space-y-1">
          <span>{field.origin ? `Ключ API · ${field.name.slice('credential:'.length)} · ${field.origin}` : fieldLabels[field.name] ?? field.name}</span>
          <Input
            name={field.name}
            type={field.secret ? 'password' : field.name === 'returnUrl' ? 'url' : 'text'}
            autoComplete={field.secret ? 'new-password' : undefined}
            maxLength={2048}
            defaultValue={field.secret ? undefined : field.value ?? undefined}
            placeholder={field.confirmed && field.secret ? 'Сохранён' : undefined}
            disabled={disabled || !field.editable}
          />
          {!field.editable && <span className="block text-xs text-muted">
            {field.origin ? 'Выберите сервис для сохранения ключа.' : 'Ключ доступен для ввода в локальной сессии.'}
          </span>}
        </Label>
      ))}
      <Button type="submit" size="sm" variant="secondary" disabled={disabled || !block.fields.some((field) => field.editable)}>
        Сохранить настройки
      </Button>
      {feedback && <p role="status" className="text-xs text-muted">{feedback}</p>}
    </form>
  )
}

export function CopilotIntegrationForms({
  session, workflowTitles, disabled, onSave,
}: {
  session: CopilotSessionSnapshot
  workflowTitles: string[]
  disabled: boolean
  onSave: SaveCopilotConfiguration
}) {
  const hasSales = session.service_settings?.includes('sales')
  if (!hasSales && !session.workflow_configuration?.some((configuration) => configuration?.blocks.length)) {
    return null
  }

  const pendingFields = session.workflow_builds?.reduce((total, build) => total + (build?.configuration_pending ?? 0), 0) ?? 0

  return (
    <details className="shrink-0 border-b border-border bg-sidebar/50">
      <summary className="cursor-pointer px-5 py-3 text-sm font-medium">
        Настройки интеграций
        {pendingFields > 0 && <span className="ml-2 text-xs font-normal text-muted">Осталось полей: {pendingFields}</span>}
      </summary>
      <div className="max-h-[35dvh] space-y-3 overflow-y-auto px-5 pb-3">
        {hasSales && (
          <div className="space-y-2 rounded-lg border border-border p-3">
            <h3 className="text-xs font-medium">ЮKassa</h3>
            {session.context ? (
              <SalesSettings key={session.context.serviceId} serviceId={session.context.serviceId} inChat disabled={disabled} />
            ) : (
              <p className="text-xs text-muted">Выберите сервис и начните сессию для подключения магазина.</p>
            )}
          </div>
        )}
        {session.workflow_configuration?.map((configuration, index) => {
          if (!configuration?.blocks.length) return null
          const title = workflowTitles[index] ?? 'Сценарий ' + (index + 1)
          const pending = session.workflow_builds?.[index]?.configuration_pending
          return (
            <details key={configuration.id} open={pending || configuration.blocks.length === 1 ? true : undefined} className="space-y-2">
              <summary className="cursor-pointer text-xs">
                {title} · {pending ? 'осталось полей: ' + pending : 'настройки заполнены'}
              </summary>
              {configuration.blocks.map((block) => (
                <SettingsForm
                  key={block.block_id}
                  block={block}
                  disabled={disabled}
                  save={(values) => onSave(index, configuration.id, block.block_id, values)}
                />
              ))}
            </details>
          )
        })}
      </div>
    </details>
  )
}
