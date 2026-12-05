import { useMemo, useState, type FormEvent } from 'react'
import { Badge, Button, Input, JsonViewer, Label, MermaidDiagram } from '@/components/ui'
import { ComponentExplorer } from '@/features/scenarios/ComponentExplorer'
import { buildWorkflowMermaid } from '@/features/scenarios/mermaid-builders'
import type { CopilotBlock, CopilotBuild, CopilotConfiguration } from '@/lib/api'

export type SaveCopilotConfiguration = (
  workflowIndex: number, buildId: string, blockId: string, values: Record<string, string>,
) => Promise<void>

const statusLabels = { ready: 'Готов', draft: 'Черновик', blocked: 'Заблокирован' }
const fieldLabels: Record<string, string> = {
  shopId: 'ID магазина ЮKassa',
  returnUrl: 'Адрес возврата после оплаты',
  secretKey: 'Секретный ключ ЮKassa',
  model: 'Идентификатор модели',
}
const integrationLabels: Record<string, string> = {
  create_invoice: 'ЮKassa', generate_audio: 'Генерация аудио', generate_video: 'Генерация видео',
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
      <p className="text-xs font-medium">{integrationLabels[block.block_type] ?? block.block_type} · {block.block_id}</p>
      {block.fields.map((field) => (
        <Label key={field.name} className="block space-y-1">
          <span>{fieldLabels[field.name] ?? field.name}</span>
          <Input
            name={field.name}
            type={field.secret ? 'password' : field.name === 'returnUrl' ? 'url' : 'text'}
            autoComplete={field.secret ? 'off' : undefined}
            defaultValue={field.secret ? undefined : field.value ?? undefined}
            placeholder={field.confirmed && field.secret ? 'Сохранён' : undefined}
            disabled={disabled || !field.editable}
          />
        </Label>
      ))}
      <Button type="submit" size="sm" variant="secondary" disabled={disabled || !block.fields.some((field) => field.editable)}>
        Сохранить настройки
      </Button>
      {feedback && <p role="status" className="text-xs text-muted">{feedback}</p>}
    </form>
  )
}

export function CopilotWorkflowGraph({
  blocks, build, configuration, workflowIndex, busy, onSave,
}: {
  blocks: CopilotBlock[]
  build: CopilotBuild
  configuration: CopilotConfiguration | null | undefined
  workflowIndex: number
  busy: boolean
  onSave: SaveCopilotConfiguration
}) {
  const [selectedId, setSelectedId] = useState<string | null>(null)
  const graph = useMemo(() => buildWorkflowMermaid({
    blocks: blocks.map((block) => ({ ...block, metadata: JSON.stringify(block.metadata) })),
    direction: 'TD',
    showButtonTransitions: true,
  }), [blocks])
  const selectedBlock = blocks.find((block) => block.id === selectedId)
  const notes = [
    ...build.block_issues,
    ...build.findings.map((item) => item.requirement_id + ' · ' + item.message),
    ...(build.workflow_issues ?? []).map((item) =>
      [item.requirement_id, ...item.block_ids, item.message].join(' · ')),
  ]

  return (
    <section className="space-y-3 border-t border-border pt-3" aria-label="Граф сценария">
      <div className="flex items-center justify-between gap-2 text-xs">
        <span>Блоки · {build.block_count}</span>
        <Badge variant={build.status === 'ready' ? 'analytics' : 'default'}>{statusLabels[build.status]}</Badge>
      </div>
      <ComponentExplorer key={workflowIndex} selected={selectedBlock}>
      {blocks.length > 0 && (
        <MermaidDiagram
          code={graph.code}
          compact
          title="Граф переходов"
          onNodeClick={(id) => setSelectedId(graph.nodeMap.get(id)?.id ?? null)}
        />
      )}
      {selectedBlock && !selectedBlock.metadata.definition && <JsonViewer title={selectedBlock.id} data={selectedBlock.metadata} />}
      </ComponentExplorer>
      {blocks.length > 0 && build.workflow_issues === null && build.block_issues.length === 0 && (
        <p className="text-xs text-muted">Ожидает сверки с требованиями.</p>
      )}
      {notes.length > 0 && (
        <div className="space-y-1.5 text-xs">
          <h5 className="font-medium">Что мешает запуску</h5>
          <ul className="list-disc space-y-1 pl-4 text-secondary">
            {notes.map((note, index) => <li key={index}>{note}</li>)}
          </ul>
        </div>
      )}
      {configuration && configuration.blocks.length > 0 && (
        <details open={build.configuration_pending > 0} className="space-y-2">
          <summary className="cursor-pointer text-xs">
            {build.configuration_pending ? 'Настройки интеграций · осталось ' + build.configuration_pending : 'Настройки интеграций · заполнены'}
          </summary>
          {configuration.blocks.map((block) => (
            <SettingsForm
              key={configuration.id + ':' + block.block_id}
              block={block}
              disabled={busy}
              save={(values) => onSave(workflowIndex, configuration.id, block.block_id, values)}
            />
          ))}
        </details>
      )}
    </section>
  )
}
