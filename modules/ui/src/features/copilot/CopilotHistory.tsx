import { useInfiniteQuery, useMutation } from '@tanstack/react-query'
import { Check, History, Loader2, MessageSquare } from 'lucide-react'
import type { CopilotSessionSummaryDto, ServiceDto } from 's1-ui-api'
import { Button, EmptyState, SlideOverDrawer } from '@/components/ui'
import { copilotHistoryApi, type CopilotSessionSnapshot } from '@/lib/api'
import { openCopilotSession } from '@/lib/copilot-store'
import { queryKeys } from '@/lib/query-keys'
import { cn } from '@/lib/utils'

interface HistoryProps {
  service: ServiceDto
  currentId?: string
  onSelect: (session: CopilotSessionSnapshot) => void
  onClose: () => void
}

const time = new Intl.DateTimeFormat('ru', { hour: '2-digit', minute: '2-digit' })
const date = new Intl.DateTimeFormat('ru', { day: 'numeric', month: 'long', year: 'numeric' })

function groupByDay(sessions: CopilotSessionSummaryDto[]) {
  const today = new Date()
  const yesterday = new Date(today)
  yesterday.setDate(today.getDate() - 1)
  const groups = new Map<string, CopilotSessionSummaryDto[]>()
  for (const session of sessions) {
    const day = session.updated.toDateString()
    const label = day === today.toDateString() ? 'Сегодня'
      : day === yesterday.toDateString() ? 'Вчера' : date.format(session.updated)
    if (!groups.has(label)) groups.set(label, [])
    groups.get(label)!.push(session)
  }
  return groups
}

export function CopilotHistory({ service, currentId, onSelect, onClose }: HistoryProps) {
  const history = useInfiniteQuery({
    queryKey: queryKeys.copilotHistory(service.id),
    initialPageParam: 0,
    queryFn: ({ pageParam, signal }) =>
      copilotHistoryApi.listCopilotSessions({ serviceId: service.id, page: pageParam, size: 20 }, { signal }),
    getNextPageParam: ({ page, size, total }) => (page + 1) * size < total ? page + 1 : undefined,
    gcTime: 0,
    retry: false,
  })
  const select = useMutation({
    mutationFn: async (id: string) => {
      const session = await openCopilotSession(id, service.id)
      if (!session) throw new Error('Диалог больше недоступен.')
      return session
    },
  })
  const loaded = history.data?.pages.flatMap((page) => page.items) ?? []
  const items = Array.from(new Map(loaded.map((item) => [item.id, item])).values())
  return (
    <SlideOverDrawer
      open
      onOpenChange={(open) => { if (!open) onClose() }}
      title="История диалогов"
      subtitle={service.name}
      className="max-w-[420px]"
    >
      {history.isPending && (
        <p role="status" className="flex items-center gap-2 text-sm text-muted">
          <Loader2 className="h-4 w-4 animate-spin" /> Загружаю диалоги…
        </p>
      )}
      {history.isSuccess && items.length === 0 && (
        <EmptyState
          icon={<History className="h-5 w-5" />}
          title="Здесь пока нет диалогов"
          description="Диалог появится после первого сообщения в этом сервисе."
          action={<Button size="sm" onClick={onClose}>Вернуться в чат</Button>}
        />
      )}
      {Array.from(groupByDay(items), ([day, sessions]) => (
        <section key={day} className="mb-5 space-y-1">
          <h3 className="px-2 pb-1 text-xs font-medium text-muted">{day}</h3>
          {sessions.map(({ id, title, updated }) => {
            const active = id === currentId
            return (
              <button
                key={id}
                type="button"
                aria-current={active ? 'true' : undefined}
                disabled={select.isPending}
                onClick={() => active ? onClose() : select.mutate(id, { onSuccess: onSelect })}
                className={cn(
                  'flex w-full cursor-pointer items-start gap-3 rounded-xl border px-3 py-3 text-left transition-colors disabled:cursor-wait',
                  active ? 'border-domain-copilot/30 bg-domain-copilot/10' : 'border-transparent hover:bg-elevated',
                )}
              >
                {select.isPending && select.variables === id ? (
                  <Loader2 className="mt-0.5 h-4 w-4 shrink-0 animate-spin" />
                ) : active ? (
                  <Check className="mt-0.5 h-4 w-4 shrink-0 text-domain-copilot" />
                ) : (
                  <MessageSquare className="mt-0.5 h-4 w-4 shrink-0 text-muted" />
                )}
                <span className="min-w-0 flex-1">
                  <span className="line-clamp-2 text-sm leading-5 break-words">{title}</span>
                  {active && <span className="mt-1 block text-xs text-domain-copilot">Текущий диалог</span>}
                </span>
                <time dateTime={updated.toISOString()} className="mt-0.5 text-xs text-muted tabular-nums">
                  {time.format(updated)}
                </time>
              </button>
            )
          })}
        </section>
      ))}
      {select.isError && <p role="alert" className="text-sm text-domain-danger">Не удалось открыть диалог. Попробуйте ещё раз.</p>}
      {history.isError && (
        <div role="alert" className="space-y-2 text-sm">
          <p>Не удалось загрузить историю.</p>
          <Button size="sm" variant="outline" onClick={() => void (history.isFetchNextPageError ? history.fetchNextPage() : history.refetch())}>
            Повторить
          </Button>
        </div>
      )}
      {history.hasNextPage && !history.isError && (
        <Button
          className="w-full"
          variant="outline"
          disabled={history.isFetchingNextPage}
          onClick={() => void history.fetchNextPage()}
        >
          {history.isFetchingNextPage ? 'Загружаю…' : 'Показать ещё'}
        </Button>
      )}
    </SlideOverDrawer>
  )
}
