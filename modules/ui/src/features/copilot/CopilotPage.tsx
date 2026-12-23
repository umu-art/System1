import { useMutation, useQueryClient } from '@tanstack/react-query'
import { ArrowRight, Bot, History, Loader2, Mic, Plus, Send, Sparkles, Square } from 'lucide-react'
import { useEffect, useRef, useState, type FormEvent } from 'react'
import { Button, CopyChip, SegmentedTabs, Textarea } from '@/components/ui'
import { copilotApi } from '@/lib/api'
import { useAppState } from '@/lib/app-state'
import { queryKeys } from '@/lib/query-keys'
import { useCopilotSession } from '@/lib/copilot-store'
import { cn, shortUuid } from '@/lib/utils'
import { toast } from 'sonner'
import { CopilotInspector, type InspectorTab } from './CopilotInspector'
import { CopilotHistory } from './CopilotHistory'
import { parseSpecification, parseValidation, STARTER_PROMPTS } from './copilot-spec'
import { CopilotIntegrationForms, type SaveCopilotConfiguration } from './CopilotIntegrationForms'
import { useVoiceInput } from './useVoiceInput'

type MobilePane = 'chat' | 'inspector'

export function CopilotPage() {
  const { activeService, services, servicesLoading } = useAppState()
  if (servicesLoading || (!activeService && services.length > 0)) {
    return <p role="status" className="p-5 text-sm text-muted">Загружаю сервис…</p>
  }
  return <CopilotChat key={activeService?.id ?? 'standalone'} />
}

function CopilotChat() {
  const { activeService, services } = useAppState()
  const { session, setSession, restoring, pending, restoreFailed, retryRestore } = useCopilotSession(activeService?.id)
  const [historyOpen, setHistoryOpen] = useState(false)
  const queryClient = useQueryClient()
  const createSession = () => copilotApi.createSession(
    activeService ? { serviceId: activeService.id, userId: activeService.ownerId } : undefined,
  )
  const publishMutation = useMutation({
    mutationFn: ({ id, revision }: { id: string; revision: number }) =>
      copilotApi.publishWorkflows(id, revision),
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
  }, [session?.id, session?.dialog.length, pendingUserMessage, sendMessageMutation.isPending])

  const chatBusy = restoring || createSessionMutation.isPending || sendMessageMutation.isPending
    || configurationBusy || publishMutation.isPending
  const linkedService = services.find((service) => service.id === session?.context?.serviceId)
  const hasReadyGraph = session?.workflow_builds?.some((build) => build?.status === 'ready')
  const switchingDisabled = chatBusy || voice.phase !== 'idle'
  const composerBusy = switchingDisabled || pending || (restoreFailed && !session)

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
        <div className="flex flex-wrap items-center justify-between gap-2 border-b border-border bg-sidebar/50 px-4 py-3">
          <div className="flex min-w-0 items-center gap-2.5">
            <Bot className="h-4 w-4 shrink-0 text-domain-copilot" />
            <span className="truncate text-xs font-medium text-foreground">
              {session ? `Редакция #${session.revision}` : 'Копилот'}
            </span>
            {session && <CopyChip value={session.id} />}
          </div>
          <div className="ml-auto flex items-center gap-2">
            {activeService && (
              <Button size="sm" variant="ghost" disabled={switchingDisabled} onClick={() => setHistoryOpen(true)}>
                <History className="h-3.5 w-3.5" />
                История
              </Button>
            )}
            <Button
              size="sm"
              variant="secondary"
              disabled={switchingDisabled}
              onClick={() => createSessionMutation.mutate()}
            >
              <Plus className="h-3.5 w-3.5" />
              Новая сессия
            </Button>
          </div>
        </div>

        {historyOpen && activeService && (
          <CopilotHistory
            service={activeService}
            currentId={session?.id}
            onClose={() => setHistoryOpen(false)}
            onSelect={(snap) => {
              setSession(snap)
              setHistoryOpen(false)
              publishMutation.reset()
              setInput('')
              setInspectorTab(snap.workflow_blocks?.some((blocks) => blocks?.length) ? 'map' : 'spec')
            }}
          />
        )}
        {session?.context && (
          <div className="space-y-2 border-b border-border bg-sidebar/50 px-5 py-2">
            <div className="flex items-center justify-between gap-3">
              <span className="truncate text-xs text-muted">
                Сервис: {linkedService?.name ?? session.context.serviceId}
              </span>
              <Button
                size="sm"
                variant="secondary"
                disabled={!hasReadyGraph || composerBusy}
                onClick={() => publishMutation.mutate({ id: session.id, revision: session.revision })}
              >
                {publishMutation.isPending ? 'Сохраняю…' : 'Сохранить в сервис'}
              </Button>
            </div>
            {publishMutation.error && <p role="alert" className="text-xs text-domain-danger">{publishMutation.error.message}</p>}
            {publishMutation.data && (
              <ul aria-live="polite" className="space-y-1 text-xs text-muted">
                {publishMutation.data.results.map((result) => (
                  <li key={result.workflowId}>
                    {result.title} — {result.status === 'published' ? 'сохранён' : result.message}
                  </li>
                ))}
              </ul>
            )}
          </div>
        )}
        {hasReadyGraph && !session?.context && (
          <p className="border-b border-border px-5 py-2 text-xs text-muted">
            Для сохранения выберите сервис и начните новую сессию.
          </p>
        )}

        <div ref={scrollRef} className="min-h-0 flex-1 space-y-3 overflow-y-auto p-5">
          {restoring ? (
            <p role="status" className="flex items-center gap-2 text-sm text-muted">
              <Loader2 className="h-4 w-4 animate-spin" /> Восстанавливаю диалог…
            </p>
          ) : restoreFailed && !session ? (
            <div role="alert" className="space-y-3 text-sm">
              <p>Не удалось восстановить диалог.</p>
              <Button variant="outline" size="sm" onClick={retryRestore}>Повторить</Button>
            </div>
          ) : (!session || session.dialog.length === 0) && !pendingUserMessage ? (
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

              {pending && restoreFailed ? (
                <Button size="sm" variant="outline" onClick={retryRestore}>Повторить загрузку ответа</Button>
              ) : (sendMessageMutation.isPending || pending) && (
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
                  disabled={!voice.enabled || (composerBusy && voice.phase !== 'recording')}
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
        key={session?.id}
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
