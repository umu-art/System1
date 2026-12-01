import { useMutation } from '@tanstack/react-query'
import { Bot, Loader2, Plus, Send } from 'lucide-react'
import { useEffect, useRef, useState, type FormEvent } from 'react'
import { Badge, Button, Card, ErrorBoundary, JsonViewer, SegmentedTabs, Textarea } from '@/components/ui'
import { copilotApi, type CopilotSessionSnapshot } from '@/lib/api'
import { cn, shortUuid } from '@/lib/utils'
import { toast } from 'sonner'

type InspectorTab = 'spec' | 'trace'

export function CopilotPage() {
  const [session, setSession] = useState<CopilotSessionSnapshot | null>(null)
  const [input, setInput] = useState('')
  const [inspectorTab, setInspectorTab] = useState<InspectorTab>('spec')
  const scrollRef = useRef<HTMLDivElement>(null)

  const createSessionMutation = useMutation({
    mutationFn: () => copilotApi.createSession(),
    onSuccess: (snap) => {
      setSession(snap)
      toast.success(`Сессия копилота создана (${shortUuid(snap.id)})`)
    },
  })

  const sendMessageMutation = useMutation({
    mutationFn: async (text: string) => {
      let current = session
      if (!current) {
        current = await copilotApi.createSession()
        setSession(current)
      }
      return copilotApi.sendMessage(current.id, text)
    },
    onSuccess: (snap) => {
      setSession(snap)
      setInput('')
    },
  })

  useEffect(() => {
    scrollRef.current?.scrollTo({ top: scrollRef.current.scrollHeight, behavior: 'smooth' })
  }, [session?.dialog.length, sendMessageMutation.isPending])

  const handleSubmit = (e: FormEvent) => {
    e.preventDefault()
    const trimmed = input.trim()
    if (!trimmed || sendMessageMutation.isPending) return
    sendMessageMutation.mutate(trimmed)
  }

  return (
    <div className="flex h-full min-h-0">
      {/* Left: Real Copilot Chat */}
      <div className="flex min-w-0 flex-1 flex-col border-r border-border">
        <div className="flex items-center justify-between gap-3 border-b border-border px-5 py-3">
          <div className="flex items-center gap-2.5 min-w-0">
            <Bot className="h-4 w-4 text-domain-copilot" />
            <span className="text-xs font-medium text-foreground">
              {session ? `Сессия ${shortUuid(session.id)} · rev ${session.revision}` : 'Новый диалог'}
            </span>
          </div>
          <Button
            size="sm"
            variant="secondary"
            disabled={createSessionMutation.isPending || sendMessageMutation.isPending}
            onClick={() => createSessionMutation.mutate()}
          >
            <Plus className="h-3.5 w-3.5" />
            Новая сессия
          </Button>
        </div>

        <div ref={scrollRef} className="flex-1 space-y-3 overflow-y-auto p-5">
          {!session || session.dialog.length === 0 ? (
            <div className="flex h-full flex-col items-center justify-center text-center">
              <p className="text-sm font-medium text-foreground">
                Опишите бизнес-процесс для сборки сценария
              </p>
              <p className="mt-1 max-w-sm text-xs text-muted">
                Сообщения уходят напрямую в живой `s1-scenario-builder` на stage. Сессия создастся автоматически при первом сообщении.
              </p>
            </div>
          ) : (
            session.dialog.map((msg, idx) => {
              const isUser = msg.role === 'user'
              return (
                <div
                  key={`${idx}-${msg.role}`}
                  className={cn('flex flex-col', isUser ? 'items-end' : 'items-start')}
                >
                  <div
                    className={cn(
                      'max-w-xl whitespace-pre-wrap rounded-xl px-4 py-2.5 text-sm leading-relaxed',
                      isUser
                        ? 'bg-inverted text-inverted-foreground'
                        : 'border border-border bg-surface text-foreground',
                    )}
                  >
                    {typeof msg.content === 'string'
                      ? msg.content
                      : JSON.stringify(msg.content, null, 2)}
                  </div>
                </div>
              )
            })
          )}

          {sendMessageMutation.isPending && (
            <div className="flex items-center gap-2 text-xs text-muted">
              <Loader2 className="h-3.5 w-3.5 animate-spin" />
              Копилот отвечает…
            </div>
          )}
        </div>

        <form onSubmit={handleSubmit} className="border-t border-border bg-sidebar p-4">
          <div className="flex items-end gap-2">
            <Textarea
              value={input}
              onChange={(e) => setInput(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === 'Enter' && !e.shiftKey) {
                  e.preventDefault()
                  if (input.trim() && !sendMessageMutation.isPending) {
                    sendMessageMutation.mutate(input.trim())
                  }
                }
              }}
              placeholder="Например: Хочу Telegram-бота, который продаёт видеопоздравления от Деда Мороза…"
              className="min-h-[44px] max-h-36 resize-none py-2.5"
            />
            <Button
              type="submit"
              disabled={!input.trim() || sendMessageMutation.isPending}
              className="h-[44px] shrink-0"
            >
              <Send className="h-3.5 w-3.5" />
              Отправить
            </Button>
          </div>
        </form>
      </div>

      {/* Right: Real Specification & Tool Trace */}
      <div className="hidden w-[400px] shrink-0 flex-col bg-sidebar lg:flex">
        <div className="flex items-center justify-between border-b border-border px-4 py-2.5">
          <SegmentedTabs
            layoutId="copilot-inspector"
            value={inspectorTab}
            onChange={setInspectorTab}
            options={[
              { value: 'spec', label: 'Спецификация', badge: session?.revision ?? 0 },
              { value: 'trace', label: 'Трассировка', badge: session?.trace.length ?? 0 },
            ]}
          />
        </div>

        <div className="flex-1 overflow-y-auto p-4">
          {inspectorTab === 'spec' ? (
            <div className="space-y-4">
              {session?.specification ? (
                <ErrorBoundary
                  resetKey={session.revision}
                  title="Не удалось отобразить спецификацию"
                >
                  <SpecificationView
                    specification={session.specification}
                    revision={session.revision}
                    validated={Boolean(session.validation)}
                  />
                </ErrorBoundary>
              ) : (
                <div className="py-12 text-center text-xs text-muted">
                  Спецификация появится здесь, когда копилот вызовет `save_specification`
                </div>
              )}

              {session?.validation && (
                <JsonViewer title="Validation" data={session.validation} />
              )}
            </div>
          ) : (
            <div className="space-y-3">
              {!session || session.trace.length === 0 ? (
                <div className="py-12 text-center text-xs text-muted">
                  Вызовов инструментов пока не было
                </div>
              ) : (
                session.trace.map((ev, i) => (
                  <Card key={`${ev.turn}-${ev.tool}-${i}`} className="p-3.5 space-y-2">
                    <div className="flex items-center justify-between font-mono text-[11px]">
                      <Badge variant="copilot">{ev.tool}</Badge>
                      <span className="text-muted">turn {ev.turn}</span>
                    </div>
                    <JsonViewer title="arguments" data={ev.arguments} />
                    {ev.result !== null && ev.result !== undefined && (
                      <JsonViewer title="result" data={ev.result} />
                    )}
                  </Card>
                ))
              )}
            </div>
          )}
        </div>
      </div>
    </div>
  )
}

function SpecificationView({
  specification,
  revision,
  validated,
}: {
  specification: unknown
  revision: number
  validated: boolean
}) {
  if (typeof specification === 'string') {
    return (
      <Card className="p-4">
        <div className="mb-2 flex items-center justify-between">
          <span className="font-mono text-[11px] text-muted">revision #{revision}</span>
          {validated && <Badge variant="analytics">validated</Badge>}
        </div>
        <pre className="whitespace-pre-wrap font-sans text-xs leading-relaxed text-foreground">
          {specification}
        </pre>
      </Card>
    )
  }

  if (specification && typeof specification === 'object') {
    const obj = specification as Record<string, unknown>
    const hasPrd = typeof obj.prd === 'string' && obj.prd.trim().length > 0
    const hasWorkflows = obj.workflows !== undefined

    if (hasPrd || hasWorkflows) {
      return (
        <div className="space-y-3">
          <div className="flex items-center justify-between px-1">
            <span className="font-mono text-[11px] text-muted">revision #{revision}</span>
            {validated && <Badge variant="analytics">validated</Badge>}
          </div>
          {hasPrd && (
            <Card className="p-4">
              <div className="mb-2 font-mono text-[10px] uppercase tracking-wider text-muted">
                PRD
              </div>
              <pre className="whitespace-pre-wrap font-sans text-xs leading-relaxed text-foreground">
                {obj.prd as string}
              </pre>
            </Card>
          )}
          {hasWorkflows && <JsonViewer title="Workflows" data={obj.workflows} />}
        </div>
      )
    }
  }

  return <JsonViewer title={`Specification · rev #${revision}`} data={specification} />
}
