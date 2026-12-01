import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { AlertTriangle, Ban, Check, Copy, Filter, Plus, ShieldCheck, Terminal, X } from 'lucide-react'
import { Popover } from 'radix-ui'
import { useState, type FormEvent } from 'react'
import type { ServiceClientDto } from 's1-ui-api'
import { Badge, Button, Card, Input, JsonViewer, Label, Modal } from '@/components/ui'
import { clientsApi } from '@/lib/api'
import { useAppState } from '@/lib/app-state'
import { setDebugDrawerOpen } from '@/lib/debug-log'
import { cn, formatDateTime, shortUuid } from '@/lib/utils'
import { toast } from 'sonner'

type ClientFilter = 'all' | 'blocked' | 'restricted'

const FILTER_LABELS: Record<ClientFilter, string> = {
  all: 'Все статусы',
  blocked: 'Заблокированные',
  restricted: 'Ограничены тарифом',
}

export function ClientsPage() {
  const queryClient = useQueryClient()
  const { activeServiceId, activeService } = useAppState()

  const [filter, setFilter] = useState<ClientFilter>('all')
  const [filterOpen, setFilterOpen] = useState(false)
  const [createOpen, setCreateOpen] = useState(false)
  const [selectedClient, setSelectedClient] = useState<ServiceClientDto | null>(null)
  const [copiedId, setCopiedId] = useState<string | null>(null)

  const [displayName, setDisplayName] = useState('')
  const [language, setLanguage] = useState('ru')
  const [phone, setPhone] = useState('')
  const [email, setEmail] = useState('')

  const clientsQuery = useQuery({
    queryKey: ['clients', activeServiceId, filter],
    enabled: Boolean(activeServiceId),
    queryFn: () =>
      clientsApi.listClients({
        serviceId: activeServiceId,
        blocked: filter === 'blocked' ? true : undefined,
        restricted: filter === 'restricted' ? true : undefined,
        page: 0,
        size: 100,
      }),
  })

  const clients = clientsQuery.data?.items ?? []

  const createMutation = useMutation({
    mutationFn: () =>
      clientsApi.createClient({
        createClientRequest: {
          displayName: displayName.trim(),
          language: language.trim() || undefined,
          phone: phone.trim() || undefined,
          email: email.trim() || undefined,
        },
      }),
    onSuccess: (created) => {
      toast.success(`Клиент ${created.displayName} создан (${shortUuid(created.id)})`)
      setCreateOpen(false)
      setDisplayName('')
      setPhone('')
      setEmail('')
      void queryClient.invalidateQueries({ queryKey: ['clients', activeServiceId] })
    },
  })

  const blockMutation = useMutation({
    mutationFn: ({ clientId, blocked }: { clientId: string; blocked: boolean }) =>
      blocked
        ? clientsApi.unblockClient({
            serviceClientRequest: { clientId, serviceId: activeServiceId },
          })
        : clientsApi.blockClient({
            serviceClientRequest: { clientId, serviceId: activeServiceId },
          }),
    onSuccess: (res) => {
      toast.success(res.blocked ? 'Клиент заблокирован' : 'Клиент разблокирован')
      setSelectedClient(res)
      void queryClient.invalidateQueries({ queryKey: ['clients', activeServiceId] })
    },
  })

  const handleCopy = async (id: string) => {
    await navigator.clipboard.writeText(id)
    setCopiedId(id)
    setTimeout(() => setCopiedId(null), 1400)
  }

  const handleCreate = (e: FormEvent) => {
    e.preventDefault()
    if (!displayName.trim()) return
    createMutation.mutate()
  }

  return (
    <div className="mx-auto max-w-6xl space-y-5 p-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex items-center gap-2.5 text-xs text-muted">
          <span>
            Клиентов:{' '}
            <span className="font-mono text-foreground">{clientsQuery.data?.total ?? 0}</span>
          </span>
          {filter !== 'all' && (
            <button
              type="button"
              onClick={() => setFilter('all')}
              className="inline-flex items-center gap-1 rounded-full border border-border-strong bg-elevated px-2.5 py-0.5 text-[11px] text-foreground transition-colors hover:border-foreground/40 cursor-pointer"
            >
              <span>{FILTER_LABELS[filter]}</span>
              <X className="h-3 w-3 text-muted" />
            </button>
          )}
        </div>

        <Button size="sm" onClick={() => setCreateOpen(true)}>
          <Plus className="h-3.5 w-3.5" />
          Новый клиент
        </Button>
      </div>

      {!activeServiceId ? (
        <Card className="p-10 text-center text-xs text-muted">
          Выберите активный сервис в сайдбаре.
        </Card>
      ) : clientsQuery.isError ? (
        <Card className="p-8">
          <div className="flex flex-col items-start gap-3 sm:flex-row sm:items-center sm:justify-between">
            <div className="flex items-start gap-3">
              <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0 text-domain-danger" />
              <div>
                <p className="text-sm font-medium text-foreground">
                  Не удалось загрузить клиентов сервиса «{activeService?.name}»
                </p>
                <p className="mt-0.5 font-mono text-xs text-muted">
                  GET /api/dialogs/client/list вернул ошибку — подробности в API Debug Log
                </p>
              </div>
            </div>
            <div className="flex items-center gap-2">
              <Button size="sm" variant="secondary" onClick={() => setDebugDrawerOpen(true)}>
                <Terminal className="h-3.5 w-3.5" />
                Открыть лог
              </Button>
              <Button size="sm" onClick={() => void clientsQuery.refetch()}>
                Повторить
              </Button>
            </div>
          </div>
        </Card>
      ) : (
        <Card className="overflow-hidden">
          <div className="overflow-x-auto">
            <table className="w-full text-left text-xs">
              <thead className="border-b border-border bg-subtle font-mono text-[10px] uppercase tracking-wider text-muted">
                <tr>
                  <th className="px-4 py-3 font-medium">Клиент</th>
                  <th className="px-4 py-3 font-medium">Контакты</th>
                  <th className="px-4 py-3 font-medium">
                    <Popover.Root open={filterOpen} onOpenChange={setFilterOpen}>
                      <Popover.Trigger asChild>
                        <button
                          type="button"
                          className={cn(
                            'inline-flex items-center gap-1.5 uppercase tracking-wider transition-colors hover:text-foreground cursor-pointer',
                            filter !== 'all' ? 'text-foreground' : 'text-muted',
                          )}
                        >
                          <span>Статус</span>
                          <Filter
                            className={cn(
                              'h-3 w-3',
                              filter !== 'all' ? 'fill-foreground text-foreground' : 'text-muted',
                            )}
                          />
                        </button>
                      </Popover.Trigger>
                      <Popover.Portal>
                        <Popover.Content
                          align="start"
                          sideOffset={6}
                          className="z-50 w-56 rounded-xl border border-border-strong bg-surface p-1.5 shadow-xl animate-in fade-in-0 zoom-in-95 duration-100"
                        >
                          <div className="px-2.5 py-1.5 font-mono text-[10px] uppercase tracking-wider text-muted">
                            Фильтр по статусу
                          </div>
                          {(['all', 'blocked', 'restricted'] as ClientFilter[]).map((opt) => {
                            const active = filter === opt
                            return (
                              <button
                                key={opt}
                                type="button"
                                onClick={() => {
                                  setFilter(opt)
                                  setFilterOpen(false)
                                }}
                                className={cn(
                                  'flex w-full items-center justify-between rounded-lg px-2.5 py-1.5 text-left text-xs transition-colors cursor-pointer',
                                  active
                                    ? 'bg-elevated font-medium text-foreground'
                                    : 'text-secondary hover:bg-subtle hover:text-foreground',
                                )}
                              >
                                <span>{FILTER_LABELS[opt]}</span>
                                {active && <Check className="h-3.5 w-3.5" />}
                              </button>
                            )
                          })}
                        </Popover.Content>
                      </Popover.Portal>
                    </Popover.Root>
                  </th>
                  <th className="px-4 py-3 font-medium">UUID</th>
                  <th className="px-4 py-3 font-medium">Создан</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-border">
                {clientsQuery.isLoading && (
                  <tr>
                    <td colSpan={5} className="px-4 py-8 text-center text-muted">
                      Загрузка клиентов…
                    </td>
                  </tr>
                )}
                {!clientsQuery.isLoading && clients.length === 0 && (
                  <tr>
                    <td colSpan={5} className="px-4 py-8 text-center text-muted">
                      У сервиса пока нет клиентов
                    </td>
                  </tr>
                )}
                {clients.map((c) => (
                  <tr
                    key={c.clientId}
                    onClick={() => setSelectedClient(c)}
                    className="transition-colors hover:bg-subtle/60 cursor-pointer"
                  >
                    <td className="px-4 py-3 font-medium text-foreground">
                      {c.displayName}
                      {c.language && (
                        <span className="ml-2 font-mono text-[10px] uppercase text-muted">
                          {c.language}
                        </span>
                      )}
                    </td>
                    <td className="px-4 py-3 text-secondary">
                      <div>{c.phone || '—'}</div>
                      {c.email && <div className="text-[11px] text-muted">{c.email}</div>}
                    </td>
                    <td className="px-4 py-3">
                      <div className="flex items-center gap-1.5">
                        {c.blocked && <Badge variant="danger">blocked</Badge>}
                        {c.restricted && <Badge variant="scenario">restricted</Badge>}
                        {!c.blocked && !c.restricted && <Badge variant="analytics">active</Badge>}
                      </div>
                    </td>
                    <td className="px-4 py-3 font-mono text-[11px] text-muted">
                      <button
                        type="button"
                        onClick={(e) => {
                          e.stopPropagation()
                          void handleCopy(c.clientId)
                        }}
                        className="inline-flex items-center gap-1 hover:text-foreground cursor-pointer"
                      >
                        {copiedId === c.clientId ? (
                          <Check className="h-3 w-3 text-domain-analytics" />
                        ) : (
                          <Copy className="h-3 w-3" />
                        )}
                        {shortUuid(c.clientId)}
                      </button>
                    </td>
                    <td className="px-4 py-3 font-mono text-[11px] text-muted tabular-nums whitespace-nowrap">
                      {formatDateTime(c.created)}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </Card>
      )}

      <Modal
        open={Boolean(selectedClient)}
        onOpenChange={(o) => !o && setSelectedClient(null)}
        title={selectedClient?.displayName || 'Клиент'}
        description={selectedClient?.clientId}
        className="max-w-xl"
      >
        {selectedClient && (
          <div className="space-y-4">
            <div className="flex items-center justify-between rounded-xl border border-border bg-subtle p-3.5 text-xs">
              <div className="flex items-center gap-2">
                {selectedClient.blocked && <Badge variant="danger">blocked</Badge>}
                {selectedClient.restricted && <Badge variant="scenario">restricted</Badge>}
                {!selectedClient.blocked && !selectedClient.restricted && (
                  <Badge variant="analytics">active</Badge>
                )}
              </div>
              <Button
                size="sm"
                variant={selectedClient.blocked ? 'secondary' : 'danger'}
                disabled={blockMutation.isPending}
                onClick={() =>
                  blockMutation.mutate({
                    clientId: selectedClient.clientId,
                    blocked: selectedClient.blocked,
                  })
                }
              >
                {selectedClient.blocked ? (
                  <>
                    <ShieldCheck className="h-3.5 w-3.5" />
                    Разблокировать
                  </>
                ) : (
                  <>
                    <Ban className="h-3.5 w-3.5" />
                    Заблокировать
                  </>
                )}
              </Button>
            </div>
            <JsonViewer data={selectedClient} title="ServiceClientDto" />
          </div>
        )}
      </Modal>

      <Modal
        open={createOpen}
        onOpenChange={setCreateOpen}
        title="Создать клиента"
        description="POST /api/dialogs/client"
      >
        <form onSubmit={handleCreate} className="space-y-3.5">
          <div className="space-y-1.5">
            <Label>Имя</Label>
            <Input
              required
              value={displayName}
              onChange={(e) => setDisplayName(e.target.value)}
              placeholder="Маша"
            />
          </div>
          <div className="grid grid-cols-2 gap-3">
            <div className="space-y-1.5">
              <Label>Язык</Label>
              <Input value={language} onChange={(e) => setLanguage(e.target.value)} placeholder="ru" />
            </div>
            <div className="space-y-1.5">
              <Label>Телефон</Label>
              <Input value={phone} onChange={(e) => setPhone(e.target.value)} placeholder="79161234567" />
            </div>
          </div>
          <div className="space-y-1.5">
            <Label>Email</Label>
            <Input
              type="email"
              value={email}
              onChange={(e) => setEmail(e.target.value)}
              placeholder="masha@example.com"
            />
          </div>
          <div className="flex justify-end gap-2 pt-2">
            <Button type="button" variant="ghost" onClick={() => setCreateOpen(false)}>
              Отмена
            </Button>
            <Button type="submit" disabled={createMutation.isPending}>
              Создать
            </Button>
          </div>
        </form>
      </Modal>
    </div>
  )
}
