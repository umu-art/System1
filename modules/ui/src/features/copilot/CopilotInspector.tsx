import {
  AlertTriangle,
  CheckCircle2,
  ChevronDown,
  FileText,
  GitBranch,
  HelpCircle,
} from 'lucide-react'
import { useState } from 'react'
import { Badge, Card, ErrorBoundary, JsonViewer, SegmentedTabs } from '@/components/ui'
import type { CopilotSessionSnapshot } from '@/lib/api'
import { cn } from '@/lib/utils'
import { CopilotWorkflowGraph, type SaveCopilotConfiguration } from './CopilotWorkflowGraph'
import {
  isRecord,
  type ParsedSpecification,
  type ParsedValidation,
  type ParsedWorkflow,
  type RequirementItem,
} from './copilot-spec'

export type InspectorTab = 'spec' | 'map' | 'trace' | 'json'

export function CopilotInspector({
  session,
  parsedSpec,
  parsedValidation,
  inspectorTab,
  onTabChange,
  onPickQuestion,
  visibleOnMobile,
  graphBusy,
  onSaveConfiguration,
}: {
  session: CopilotSessionSnapshot | null
  parsedSpec: ParsedSpecification | null
  parsedValidation: ParsedValidation | null
  inspectorTab: InspectorTab
  onTabChange: (tab: InspectorTab) => void
  onPickQuestion: (question: string) => void
  visibleOnMobile: boolean
  graphBusy: boolean
  onSaveConfiguration?: SaveCopilotConfiguration
}) {
  const reqMap = new Map<string, RequirementItem>(
    (parsedSpec?.prd?.requirements ?? []).map((r) => [r.id, r]),
  )

  return (
    <div
      className={cn(
        'flex w-full shrink-0 flex-col bg-sidebar lg:w-[400px] xl:w-[480px] 2xl:w-[540px]',
        !visibleOnMobile && 'hidden lg:flex',
      )}
    >
      <div className="flex items-center justify-between overflow-x-auto border-b border-border px-4 py-2.5">
        <SegmentedTabs
          layoutId="copilot-inspector"
          value={inspectorTab}
          onChange={onTabChange}
          options={[
            { value: 'spec', label: 'PRD', badge: session?.revision ?? 0 },
            { value: 'map', label: 'Карта', badge: parsedSpec?.workflows.length ?? 0 },
            { value: 'trace', label: 'Ходы', badge: session?.trace.length ?? 0 },
            { value: 'json', label: 'JSON' },
          ]}
        />
      </div>

      <div className="min-h-0 flex-1 overflow-y-auto p-4">
        {inspectorTab === 'spec' && (
          <div className="space-y-4">
            {session?.specification ? (
              <ErrorBoundary resetKey={session.revision} title="Не удалось отобразить спецификацию">
                <SpecificationView
                  specification={session.specification}
                  parsed={parsedSpec}
                  revision={session.revision}
                  validation={parsedValidation}
                  onPickQuestion={onPickQuestion}
                />
              </ErrorBoundary>
            ) : (
              <div className="flex flex-col items-center justify-center py-14 text-center">
                <FileText className="mb-2.5 h-6 w-6 text-muted" />
                <p className="text-xs font-medium text-foreground">Спецификация ещё не собрана</p>
                <p className="mt-1 max-w-xs text-[11px] text-muted">
                  Появится здесь автоматически, как только Копилот зафиксирует первую редакцию
                  PRD и сценариев.
                </p>
              </div>
            )}
          </div>
        )}

        {inspectorTab === 'map' && (
          <ErrorBoundary resetKey={session?.revision ?? 0} title="Ошибка карты сценариев">
            <WorkflowMapView
              workflows={parsedSpec?.workflows ?? []}
              reqMap={reqMap}
              session={session}
              busy={graphBusy}
              onSaveConfiguration={onSaveConfiguration}
            />
          </ErrorBoundary>
        )}

        {inspectorTab === 'trace' && <TraceTimelineView session={session} />}

        {inspectorTab === 'json' && (
          <div className="space-y-3">
            {session ? (
              <>
                <JsonViewer
                  title={`Specification · rev #${session.revision}`}
                  data={session.specification}
                />
                {session.validation && <JsonViewer title="Validation" data={session.validation} />}
                <JsonViewer title={`Trace (${session.trace.length})`} data={session.trace} />
              </>
            ) : (
              <div className="py-12 text-center text-xs text-muted">
                Нет активной сессии Копилота
              </div>
            )}
          </div>
        )}
      </div>
    </div>
  )
}

function SpecificationView({
  specification,
  parsed,
  revision,
  validation,
  onPickQuestion,
}: {
  specification: unknown
  parsed: ParsedSpecification | null
  revision: number
  validation: ParsedValidation | null
  onPickQuestion: (question: string) => void
}) {
  if (parsed?.rawString) {
    return (
      <Card className="p-4">
        <div className="mb-2 flex items-center justify-between">
          <span className="font-mono text-[11px] text-muted">редакция #{revision}</span>
          {validation && (
            <Badge variant={validation.issues.length === 0 ? 'analytics' : 'scenario'}>
              {validation.issues.length === 0 ? 'Проверено' : `${validation.issues.length} замеч.`}
            </Badge>
          )}
        </div>
        <pre className="whitespace-pre-wrap font-sans text-xs leading-relaxed text-foreground">
          {parsed.rawString}
        </pre>
      </Card>
    )
  }

  if (!parsed?.prd) {
    return <JsonViewer title={`Specification · rev #${revision}`} data={specification} />
  }

  const { prd } = parsed

  return (
    <div className="space-y-4">
      <Card className="p-4 space-y-3">
        <div className="flex items-start justify-between gap-2">
          <div>
            <div className="font-mono text-[10px] uppercase tracking-wider text-muted">
              PRD · Редакция #{revision}
            </div>
            <h3 className="mt-1 text-sm font-semibold tracking-tight text-foreground">
              {prd.title}
            </h3>
          </div>
          {validation && (
            <Badge
              variant={
                validation.issues.length === 0 && validation.questions.length === 0
                  ? 'analytics'
                  : 'scenario'
              }
            >
              {validation.issues.length === 0 && validation.questions.length === 0
                ? 'Валидация пройдена'
                : 'Есть уточнения'}
            </Badge>
          )}
        </div>

        {(prd.audience || prd.outcome) && (
          <div className="grid grid-cols-1 gap-2.5 border-t border-border pt-3 text-xs">
            {prd.audience && (
              <div>
                <div className="font-mono text-[10px] uppercase text-muted">Аудитория</div>
                <p className="mt-0.5 leading-relaxed text-secondary">{prd.audience}</p>
              </div>
            )}
            {prd.outcome && (
              <div>
                <div className="font-mono text-[10px] uppercase text-muted">Ожидаемый результат</div>
                <p className="mt-0.5 leading-relaxed text-secondary">{prd.outcome}</p>
              </div>
            )}
          </div>
        )}
      </Card>

      {validation && (validation.issues.length > 0 || validation.questions.length > 0) && (
        <Card className="border-domain-scenario/30 bg-domain-scenario/6 p-4 space-y-3">
          <div className="flex items-center gap-2 text-xs font-semibold text-domain-scenario">
            <AlertTriangle className="h-3.5 w-3.5" />
            Результаты валидации спецификации
          </div>
          {validation.issues.length > 0 && (
            <div className="space-y-1.5">
              <div className="font-mono text-[10px] uppercase text-muted">
                Замечания ({validation.issues.length})
              </div>
              <ul className="space-y-1 text-xs text-foreground">
                {validation.issues.map((issue, idx) => (
                  <li key={idx} className="flex items-start gap-2">
                    <span className="mt-1.5 h-1 w-1 shrink-0 rounded-full bg-domain-scenario" />
                    <span>{issue}</span>
                  </li>
                ))}
              </ul>
            </div>
          )}
          {validation.questions.length > 0 && (
            <div className="space-y-1.5">
              <div className="font-mono text-[10px] uppercase text-muted">
                Вопросы владельцу ({validation.questions.length})
              </div>
              <div className="space-y-1.5">
                {validation.questions.map((q, idx) => (
                  <button
                    key={idx}
                    type="button"
                    onClick={() => onPickQuestion(q)}
                    className="flex w-full items-start gap-2 rounded-lg border border-border bg-surface px-2.5 py-2 text-left text-xs text-foreground transition-colors hover:border-border-strong cursor-pointer"
                  >
                    <HelpCircle className="mt-0.5 h-3.5 w-3.5 shrink-0 text-domain-copilot" />
                    <span>{q}</span>
                  </button>
                ))}
              </div>
            </div>
          )}
        </Card>
      )}

      {validation && validation.issues.length === 0 && validation.questions.length === 0 && (
        <div className="flex items-center gap-2 rounded-xl border border-domain-analytics/25 bg-domain-analytics/8 px-3.5 py-2.5 text-xs text-domain-analytics">
          <CheckCircle2 className="h-4 w-4 shrink-0" />
          Валидатор не обнаружил противоречий или открытых вопросов.
        </div>
      )}

      {prd.requirements.length > 0 && (
        <div className="space-y-2">
          <div className="px-1 font-mono text-[10px] uppercase tracking-wider text-muted">
            Требования ({prd.requirements.length})
          </div>
          <div className="space-y-1.5">
            {prd.requirements.map((req) => (
              <Card key={req.id} className="p-3 text-xs">
                <div className="flex items-start justify-between gap-2">
                  <span className="font-mono text-[10px] text-muted">{req.id}</span>
                  <Badge
                    variant={req.source === 'proposal' ? 'copilot' : 'default'}
                    className="py-0 text-[10px]"
                  >
                    {req.source === 'proposal' ? 'Предложение AI' : 'Владелец'}
                  </Badge>
                </div>
                <p className="mt-1.5 leading-relaxed text-foreground">{req.text}</p>
              </Card>
            ))}
          </div>
        </div>
      )}
    </div>
  )
}

function WorkflowMapView({
  workflows,
  reqMap,
  session,
  busy,
  onSaveConfiguration,
}: {
  workflows: ParsedWorkflow[]
  reqMap: Map<string, RequirementItem>
  session: CopilotSessionSnapshot | null
  busy: boolean
  onSaveConfiguration?: SaveCopilotConfiguration
}) {
  const [expandedReqKey, setExpandedReqKey] = useState<string | null>(null)

  if (workflows.length === 0) {
    return (
      <div className="flex flex-col items-center justify-center py-14 text-center">
        <GitBranch className="mb-2.5 h-6 w-6 text-muted" />
        <p className="text-xs font-medium text-foreground">Карта сценариев пока пуста</p>
        <p className="mt-1 max-w-xs text-[11px] text-muted">
          Когда Копилот соберёт сценарии, здесь появятся их триггеры, исходы и связи с требованиями.
        </p>
      </div>
    )
  }

  return (
    <div className="bg-dot-grid min-h-full space-y-3 rounded-xl border border-border p-3.5">
      {workflows.map((wf, idx) => {
        const build = session?.workflow_builds?.[idx]
        return (
          <Card key={`${wf.title}-${idx}`} className="p-4 space-y-3">
            <div className="flex items-start justify-between gap-2">
              <div className="flex items-center gap-2 min-w-0">
                <span className="flex h-5 w-5 shrink-0 items-center justify-center rounded bg-domain-scenario/15 font-mono text-[10px] font-semibold text-domain-scenario tabular-nums">
                  {idx + 1}
                </span>
                <h4 className="truncate text-xs font-semibold text-foreground">{wf.title}</h4>
              </div>
              <Badge variant="scenario" className="shrink-0 py-0 text-[10px]">
                workflow
              </Badge>
            </div>

            <div className="grid grid-cols-1 gap-2 text-xs">
              {wf.trigger && (
                <div className="rounded-lg border border-border bg-subtle px-3 py-2">
                  <div className="font-mono text-[10px] uppercase text-muted">Триггер / вход</div>
                  <div className="mt-0.5 text-foreground">{wf.trigger}</div>
                </div>
              )}
              {wf.outcome && (
                <div className="rounded-lg border border-border bg-subtle px-3 py-2">
                  <div className="font-mono text-[10px] uppercase text-muted">Результат / выход</div>
                  <div className="mt-0.5 text-secondary">{wf.outcome}</div>
                </div>
              )}
            </div>

            {wf.requirementIds.length > 0 && (
              <div className="space-y-2 border-t border-border pt-2.5">
                <div className="flex flex-wrap gap-1.5">
                  {wf.requirementIds.map((reqId) => {
                    const key = `${idx}:${reqId}`
                    const active = expandedReqKey === key
                    const req = reqMap.get(reqId)
                    return (
                      <button
                        key={reqId}
                        type="button"
                        disabled={!req}
                        onClick={() => setExpandedReqKey(active ? null : key)}
                        className={cn(
                          'rounded-md border px-2 py-0.5 font-mono text-[10px] transition-colors cursor-pointer disabled:opacity-50',
                          active
                            ? 'border-domain-copilot/50 bg-domain-copilot/15 text-domain-copilot'
                            : 'border-border bg-subtle text-muted hover:border-border-strong hover:text-foreground',
                        )}
                      >
                        {reqId}
                      </button>
                    )
                  })}
                </div>

                {expandedReqKey?.startsWith(`${idx}:`) && (
                  <div className="rounded-lg border border-domain-copilot/25 bg-domain-copilot/8 p-2.5 text-xs text-foreground">
                    {reqMap.get(expandedReqKey.split(':')[1])?.text}
                  </div>
                )}
              </div>
            )}
            {build && onSaveConfiguration && (
              <CopilotWorkflowGraph
                blocks={session?.workflow_blocks?.[idx] ?? []}
                build={build}
                configuration={session?.workflow_configuration?.[idx]}
                workflowIndex={idx}
                busy={busy}
                onSave={onSaveConfiguration}
              />
            )}
          </Card>
        )
      })}
    </div>
  )
}

function TraceTimelineView({ session }: { session: CopilotSessionSnapshot | null }) {
  if (!session || session.trace.length === 0) {
    return (
      <div className="py-14 text-center text-xs text-muted">Вызовов инструментов пока не было</div>
    )
  }

  const userMessages = session.dialog.filter((m) => m.role === 'user')
  const turns: Array<{
    turn: number
    prompt?: string
    events: CopilotSessionSnapshot['trace']
  }> = []

  for (const ev of session.trace) {
    let group = turns.find((t) => t.turn === ev.turn)
    if (!group) {
      group = {
        turn: ev.turn,
        prompt: userMessages[ev.turn - 1]?.content,
        events: [],
      }
      turns.push(group)
    }
    group.events.push(ev)
  }

  return (
    <div className="space-y-4">
      {turns.map((group) => (
        <div key={group.turn} className="space-y-2">
          <div className="px-1">
            <div className="font-mono text-[10px] uppercase tracking-wider text-muted">
              Ход {group.turn}
            </div>
            {group.prompt && (
              <p className="mt-0.5 line-clamp-2 text-xs text-secondary">{group.prompt}</p>
            )}
          </div>

          <div className="space-y-2 border-l border-border pl-3">
            {group.events.map((ev, idx) => {
              const normalizedTool =
                ev.tool === 'save_draft'
                  ? 'save_specification'
                  : ev.tool === 'review_draft'
                    ? 'validate_specification'
                    : ev.tool

              const args = isRecord(ev.arguments) ? ev.arguments : null
              const res = isRecord(ev.result) ? ev.result : null

              let title = normalizedTool
              let summary = ''
              if (normalizedTool === 'ask_owner') {
                title = 'Вопрос владельцу'
                summary = typeof args?.question === 'string' ? args.question : ''
              } else if (normalizedTool === 'save_specification') {
                title =
                  typeof res?.revision === 'number'
                    ? `Сохранена спецификация · rev #${res.revision}`
                    : 'Сохранение спецификации'
                const wfs = Array.isArray(args?.workflows) ? args.workflows : []
                summary = wfs
                  .filter(isRecord)
                  .map((w) => (typeof w.title === 'string' ? w.title : ''))
                  .filter(Boolean)
                  .join(', ')
              } else if (normalizedTool === 'validate_specification') {
                title = 'Валидация спецификации'
                const issuesCount = Array.isArray(res?.specification_issues)
                  ? res.specification_issues.length
                  : Array.isArray(res?.draft_issues)
                    ? res.draft_issues.length
                    : 0
                const qCount = Array.isArray(res?.blocking_questions)
                  ? res.blocking_questions.length
                  : 0
                summary =
                  issuesCount > 0 || qCount > 0
                    ? `Замечаний: ${issuesCount} · Вопросов: ${qCount}`
                    : 'Проверка прошла без замечаний'
              } else if (normalizedTool === 'build_workflow_blocks') {
                title = 'Сборка блоков'
                summary = typeof res?.block_count === 'number' ? 'Блоки · ' + res.block_count : ''
              } else if (normalizedTool === 'validate_workflow_blocks') {
                title = 'Сверка блоков с требованиями'
                if (Array.isArray(res?.workflow_issues)) {
                  summary = res.workflow_issues.length
                    ? 'Замечаний · ' + res.workflow_issues.length
                    : 'Сверка прошла без замечаний'
                }
              }
              if (typeof res?.error === 'string') summary = res.error

              return (
                <details
                  key={`${group.turn}-${ev.tool}-${idx}`}
                  className="surface-card group rounded-xl p-3 text-xs"
                >
                  <summary className="flex items-center justify-between gap-2 list-none cursor-pointer">
                    <div className="min-w-0">
                      <div className="flex items-center gap-2">
                        <Badge variant="copilot" className="py-0 text-[10px]">
                          {normalizedTool}
                        </Badge>
                        <span className="truncate font-medium text-foreground">{title}</span>
                      </div>
                      {summary && (
                        <p className="mt-1 line-clamp-2 text-[11px] text-secondary">{summary}</p>
                      )}
                    </div>
                    <ChevronDown className="h-3.5 w-3.5 shrink-0 text-muted transition-transform group-open:rotate-180" />
                  </summary>

                  <div className="mt-3 space-y-2 border-t border-border pt-2.5">
                    <JsonViewer title="arguments" data={ev.arguments} maxHeightClass="max-h-44" />
                    {ev.result !== null && ev.result !== undefined && (
                      <JsonViewer title="result" data={ev.result} maxHeightClass="max-h-44" />
                    )}
                  </div>
                </details>
              )
            })}
          </div>
        </div>
      ))}
    </div>
  )
}
