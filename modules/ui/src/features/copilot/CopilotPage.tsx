import { useMutation, useQueryClient } from '@tanstack/react-query'
import { ArrowRight, Bot, Loader2, Mic, Plus, Send, Sparkles, Square } from 'lucide-react'
import { useEffect, useRef, useState, type FormEvent } from 'react'
import { Button, ConfirmDialog, CopyChip, SegmentedTabs, Textarea } from '@/components/ui'
import { copilotApi } from '@/lib/api'
import { useAppState } from '@/lib/app-state'
import { queryKeys } from '@/lib/query-keys'
import { useCopilotSession } from '@/lib/copilot-store'
import { cn, shortUuid } from '@/lib/utils'
import { toast } from 'sonner'
import { CopilotInspector, type InspectorTab } from './CopilotInspector'
import { parseSpecification, parseValidation, STARTER_PROMPTS } from './copilot-spec'
import { CopilotIntegrationForms, type SaveCopilotConfiguration } from './CopilotIntegrationForms'
import { useVoiceInput } from './useVoiceInput'

type MobilePane = 'chat' | 'inspector'

export function CopilotPage() {
  const { session, setSession } = useCopilotSession()
  const { activeService, services } = useAppState()
  const queryClient = useQueryClient()
  const createSession = () => copilotApi.createSession(
    activeService ? { serviceId: activeService.id, userId: activeService.ownerId } : undefined,
  )
  const publishMutation = useMutation({
    mutationFn: ({ id, revision, force }: { id: string; revision: number; force?: boolean }) =>
      copilotApi.publishWorkflows(id, revision, force),
    onSuccess: ({ results }) => {
      const context = session?.context
      const published = results.filter((result) => result.status === 'published')
      if (!context || !published.length) return
      void queryClient.invalidateQueries({ queryKey: queryKeys.workflows(context.serviceId, context.userId) })
      for (const result of published) {
        void queryClient.invalidateQueries({ queryKey: queryKeys.workflowBlocks(result.workflowId, context.userId) })
      }
    },
  })

  const [input, setInput] = useState('')
  const [pendingUserMessage, setPendingUserMessage] = useState<string | null>(null)
  const [inspectorTab, setInspectorTab] = useState<InspectorTab>('spec')
  const [mobilePane, setMobilePane] = useState<MobilePane>('chat')
  const [forcePublishOpen, setForcePublishOpen] = useState(false)
  const scrollRef = useRef<HTMLDivElement>(null)

  const [configurationBusy, setConfigurationBusy] = useState(false)
  const configurationLock = useRef(false)
  const saveConfiguration: SaveCopilotConfiguration = async (workflowIndex, buildId, blockId, values) => {
    if (!session || configurationLock.current) return
    configurationLock.current = true
    setConfigurationBusy(true)
    try {
      setSession(await copilotApi.saveConfiguration(session.id, workflowIndex, buildId, blockId, values))
      publishMutation.reset()
    } finally {
      configurationLock.current = false
      setConfigurationBusy(false)
    }
  }

  const voice = useVoiceInput(async (audio) => {
    let current = session
    if (!current) {
      current = await createSession()
      setSession(current)
    }
    const { text } = await copilotApi.transcribe(current.id, audio)
    if (!text.trim()) throw new Error('Речь не распознана. Попробуйте ещё раз.')
    setInput((value) => value ? value.trimEnd() + '\n' + text : text)
  })

  const createSessionMutation = useMutation({
    mutationFn: createSession,
    onSuccess: (snap) => {
      publishMutation.reset()
      setSession(snap)
      setPendingUserMessage(null)
      toast.success(`Сессия копилота создана (${shortUuid(snap.id)})`)
    },
  })

  const sendMessageMutation = useMutation({
    mutationFn: async (text: string) => {
      let current = session
      if (!current) {
        current = await createSession()
        setSession(current)
      }
      return copilotApi.sendMessage(current.id, text)
    },
    onMutate: (text) => {
      setPendingUserMessage(text)
      setInput('')
    },
    onSuccess: (snap) => {
      publishMutation.reset()
      setSession(snap)
      setPendingUserMessage(null)
      if (snap.workflow_blocks?.some((blocks) => blocks?.length)) setInspectorTab('map')
    },
    onError: (_err, text) => {
      setPendingUserMessage(null)
      setInput(text)
    },
  })

  useEffect(() => {
    scrollRef.current?.scrollTo({ top: scrollRef.current.scrollHeight, behavior: 'smooth' })
  }, [session?.dialog.length, pendingUserMessage, sendMessageMutation.isPending])

  const chatBusy = createSessionMutation.isPending || sendMessageMutation.isPending
    || configurationBusy || publishMutation.isPending
  const linkedService = services.find((service) => service.id === session?.context?.serviceId)
  const hasReadyGraph = session?.workflow_builds?.some((build) => build?.status === 'ready')
  const hasDraftGraph = session?.workflow_builds?.some((build) => build?.status === 'draft' && build.block_count > 0)
  const composerBusy = chatBusy || voice.phase !== 'idle'

  const handleSubmit = (e: FormEvent) => {
    e.preventDefault()
    const trimmed = input.trim()
    if (!trimmed || composerBusy) return
    sendMessageMutation.mutate(trimmed)
  }

  const parsedSpec = session?.specification ? parseSpecification(session.specification) : null
  const parsedValidation = parseValidation(session?.validation ?? null)

  return (
    <div className="flex h-full min-h-0 flex-col lg:flex-row">
      <div className="flex items-center justify-between border-b border-border bg-sidebar px-4 py-2 lg:hidden">
        <SegmentedTabs
          layoutId="copilot-mobile-pane"
          value={mobilePane}
          onChange={setMobilePane}
          options={[
            { value: 'chat', label: 'Диалог' },
            { value: 'inspector', label: 'Инспектор', badge: session?.revision ?? 0 },
          ]}
        />
      </div>

      <div
        className={cn(
          'flex min-w-0 flex-1 flex-col border-r border-border',
          mobilePane !== 'chat' && 'hidden lg:flex',
        )}
      >
        <div className="flex items-center justify-between gap-3 border-b border-border bg-sidebar/50 px-5 py-3">
          <div className="flex min-w-0 items-center gap-2.5">
            <Bot className="h-4 w-4 shrink-0 text-domain-copilot" />
            <span className="truncate text-xs font-medium text-foreground">
              {session ? `Редакция #${session.revision}` : 'Новый диалог с Копилотом'}
            </span>
            {session && <CopyChip value={session.id} />}
          </div>
          <Button
            size="sm"
            variant="secondary"
            disabled={composerBusy}
            onClick={() => createSessionMutation.mutate()}
          >
            <Plus className="h-3.5 w-3.5" />
            Новая сессия
          </Button>
        </div>

        {session?.context && (
          <div className="space-y-2 border-b border-border bg-sidebar/50 px-5 py-2">
            <div className="flex items-center justify-between gap-3">
              <span className="truncate text-xs text-muted">
                Сервис: {linkedService?.name ?? session.context.serviceId}
              </span>
              <div className="flex flex-wrap justify-end gap-2">
                <Button
                  size="sm"
                  variant="secondary"
                  disabled={!hasReadyGraph || composerBusy}
                  onClick={() => publishMutation.mutate({ id: session.id, revision: session.revision })}
                >
                  {publishMutation.isPending && !publishMutation.variables?.force ? 'Сохраняю…' : 'Сохранить в сервис'}
                </Button>
                {hasDraftGraph && (
                  <Button
                    size="sm"
                    variant="secondary"
                    disabled={composerBusy}
                    onClick={() => setForcePublishOpen(true)}
                  >
                    {publishMutation.isPending && publishMutation.variables?.force ? 'Сохраняю…' : 'Сохранить принудительно'}
                  </Button>
                )}
              </div>
            </div>
            <ConfirmDialog
              open={forcePublishOpen}
              onOpenChange={setForcePublishOpen}
              title="Сохранить незавершённые сценарии?"
              description="В графах могут оставаться ошибки или незаполненные настройки. После сохранения сценарии смогут запускаться в сервисе."
              confirmLabel="Сохранить принудительно"
              onConfirm={() => {
                setForcePublishOpen(false)
                publishMutation.mutate({ id: session.id, revision: session.revision, force: true })
              }}
            />
            {publishMutation.error && <p role="alert" className="text-xs text-domain-danger">{publishMutation.error.message}</p>}
            {publishMutation.data && (
              <ul aria-live="polite" className="space-y-1 text-xs text-muted">
                {publishMutation.data.results.map((result) => (
                  <li key={result.workflowId}>
                    {result.title} — {result.message ?? (result.status === 'published' ? 'сохранён' : 'Не удалось сохранить')}
                  </li>
                ))}
              </ul>
            )}
          </div>
        )}
        {(hasReadyGraph || hasDraftGraph) && !session?.context && (
          <p className="border-b border-border px-5 py-2 text-xs text-muted">
            Для сохранения выберите сервис и начните новую сессию.
          </p>
        )}

        <div ref={scrollRef} className="min-h-0 flex-1 space-y-3 overflow-y-auto p-5">
          {(!session || session.dialog.length === 0) && !pendingUserMessage ? (
            <div className="mx-auto flex h-full max-w-xl flex-col items-center justify-center text-center">
              <div className="mb-3 flex h-10 w-10 items-center justify-center rounded-xl border border-domain-copilot/30 bg-domain-copilot/10 text-domain-copilot">
                <Sparkles className="h-5 w-5" />
              </div>
              <p className="text-sm font-semibold text-foreground">
                Опишите бизнес-процесс для сборки сценария
              </p>
              <p className="mt-1 max-w-md text-xs leading-relaxed text-muted">
                Копилот уточнит требования, сформирует структурированный PRD, карту сценариев и
                проверит её валидатором.
              </p>

              <div className="mt-5 grid w-full grid-cols-1 gap-2 text-left">
                {STARTER_PROMPTS.map((preset) => (
                  <button
                    key={preset.title}
                    type="button"
                    disabled={composerBusy}
                    onClick={() => setInput(preset.text)}
                    className="surface-card group flex items-center justify-between gap-3 rounded-xl px-3.5 py-2.5 text-left transition-all hover:border-domain-copilot/40 hover:bg-elevated/40 cursor-pointer"
                  >
                    <div className="min-w-0">
                      <div className="text-xs font-medium text-foreground">{preset.title}</div>
                      <div className="mt-0.5 truncate text-[11px] text-muted">{preset.text}</div>
                    </div>
                    <ArrowRight className="h-3.5 w-3.5 shrink-0 text-muted transition-transform group-hover:translate-x-0.5 group-hover:text-foreground" />
                  </button>
                ))}
              </div>
            </div>
          ) : (
            <>
              {(session?.dialog ?? []).map((msg, idx) => {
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
                          ? 'bezel-primary bg-inverted text-inverted-foreground'
                          : 'surface-card text-foreground',
                      )}
                    >
                      {typeof msg.content === 'string'
                        ? msg.content
                        : JSON.stringify(msg.content, null, 2)}
                    </div>
                  </div>
                )
              })}

              {pendingUserMessage && (
                <div className="flex flex-col items-end">
                  <div className="bezel-primary max-w-xl whitespace-pre-wrap rounded-xl bg-inverted px-4 py-2.5 text-sm leading-relaxed text-inverted-foreground">
                    {pendingUserMessage}
                  </div>
                </div>
              )}

              {sendMessageMutation.isPending && (
                <div className="flex flex-col items-start">
                  <div className="surface-card inline-flex items-center gap-2.5 rounded-xl px-4 py-2.5 text-xs text-secondary">
                    <Loader2 className="h-3.5 w-3.5 animate-spin text-domain-copilot" />
                    <span>Копилот формирует ответ…</span>
                  </div>
                </div>
              )}
            </>
          )}
        </div>

        <div className="shrink-0 border-t border-border bg-sidebar">
          {session && (
            <CopilotIntegrationForms
              key={session.id}
              session={session}
              workflowTitles={parsedSpec?.workflows.map((workflow) => workflow.title) ?? []}
              disabled={composerBusy}
              onSave={saveConfiguration}
            />
          )}
          <form onSubmit={handleSubmit} className="p-4">
            <div className="flex items-end gap-2">
              <Textarea
                value={input}
                disabled={composerBusy}
                onChange={(e) => setInput(e.target.value)}
                onKeyDown={(e) => {
                  if (e.key === 'Enter' && !e.shiftKey) {
                    e.preventDefault()
                    if (input.trim() && !composerBusy) {
                      sendMessageMutation.mutate(input.trim())
                    }
                  }
                }}
                placeholder="Опишите задачу или ответьте на вопрос Копилота…"
                className="min-h-[44px] max-h-36 resize-none py-2.5"
              />
              <div className="flex shrink-0 flex-col gap-2">
                <Button
                  type="button"
                  variant="secondary"
                  disabled={!voice.enabled || chatBusy || voice.phase === 'connecting' || voice.phase === 'transcribing'}
                  aria-pressed={voice.phase === 'recording'}
                  onClick={() => void voice.toggle()}
                >
                  {voice.phase === 'recording' ? <Square className="h-3.5 w-3.5" /> : <Mic className="h-3.5 w-3.5" />}
                  {voice.phase === 'recording' ? 'Остановить' : 'Записать голос'}
                </Button>
                <Button type="submit" disabled={!input.trim() || composerBusy} className="h-[44px]">
                  <Send className="h-3.5 w-3.5" />
                  Отправить
                </Button>
              </div>
            </div>
            {voice.phase === 'connecting' && <p role="status" className="mt-2 text-xs text-muted">Подключаю микрофон…</p>}
            {voice.phase === 'transcribing' && <p role="status" className="mt-2 text-xs text-muted">Распознаю речь…</p>}
            {voice.error && <p role="alert" className="mt-2 text-xs text-domain-danger">{voice.error}</p>}
          </form>
        </div>
      </div>

      <CopilotInspector
        session={session}
        parsedSpec={parsedSpec}
        parsedValidation={parsedValidation}
        inspectorTab={inspectorTab}
        onTabChange={setInspectorTab}
        onPickQuestion={(q) => {
          setInput((prev) => (prev ? `${prev}\n${q}: ` : `По вопросу «${q}»: `))
          setMobilePane('chat')
        }}
        visibleOnMobile={mobilePane === 'inspector'}
      />
    </div>
  )
}
