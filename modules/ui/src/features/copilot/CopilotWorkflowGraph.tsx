import { useMemo, useState } from 'react'
import { Badge, JsonViewer, MermaidDiagram } from '@/components/ui'
import { ComponentExplorer } from '@/features/scenarios/ComponentExplorer'
import { buildWorkflowMermaid } from '@/features/scenarios/mermaid-builders'
import type { CopilotBlock, CopilotBuild } from '@/lib/api'

const statusLabels = { ready: 'Готов', draft: 'Черновик', blocked: 'Заблокирован' }
export function CopilotWorkflowGraph({
  blocks, build, workflowIndex,
}: {
  blocks: CopilotBlock[]
  build: CopilotBuild
  workflowIndex: number
}) {
  const [selectedId, setSelectedId] = useState<string | null>(null)
  const graph = useMemo(() => buildWorkflowMermaid({
    blocks: blocks.map((block) => ({ ...block, metadata: JSON.stringify(block.metadata) })),
    direction: 'TD',
    showButtonTransitions: true,
  }), [blocks])
  const selectedBlock = blocks.find((block) => block.id === selectedId)
  const notes = [
    ...(build.rebuild_issues ?? []).map((issue) => 'Последняя пересборка: ' + issue),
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
      {build.needs_rebuild ? (
        <p className="text-xs text-muted">Требования обновились. Граф ждёт пересборки.</p>
      ) : build.expression_check_pending ? (
        <p className="text-xs text-muted">Проверка CEL не выполнена. Граф ждёт повторной проверки.</p>
      ) : blocks.length > 0 && build.workflow_issues === null && build.block_issues.length === 0 && (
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
    </section>
  )
}
