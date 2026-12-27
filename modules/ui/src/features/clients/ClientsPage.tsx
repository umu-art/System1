import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  AlertTriangle,
  Ban,
  Check,
  Filter,
  MessageSquare,
  Plus,
  Search,
  ShieldCheck,
  Terminal,
  UserCheck,
  X,
} from 'lucide-react'
import { Popover } from 'radix-ui'
import { useMemo, useState, type FormEvent } from 'react'
import type { ServiceClientDto } from 's1-ui-api'
import {
  Badge,
  Button,
  Card,
  CopyChip,
  EmptyState,
  Input,
  JsonViewer,
  Label,
  Modal,
  SegmentedTabs,
  SlideOverDrawer,
} from '@/components/ui'
import { clientsApi, dialogsApi } from '@/lib/api'
import { useAppState } from '@/lib/app-state'
import { useCanUseAdminOperations } from '@/lib/auth'
import { setDebugDrawerOpen } from '@/lib/debug-log'
import { queryKeys, type ClientQueryFilter } from '@/lib/query-keys'
import { cn, formatDateTime, getInitials } from '@/lib/utils'
import { toast } from 'sonner'

type ClientFilter = 'all' | 'active' | 'blocked' | 'restricted'
type ClientDrawerTab = 'profile' | 'json'

const FILTER_LABELS: Record<ClientFilter, string> = {
  all: 'Все статусы',
  active: 'Активные',
  blocked: 'Заблокированные',
  restricted: 'Ограниченные',
}

export function ClientsPage() {
  const queryClient = useQueryClient()
  const { activeServiceId, activeService, openClientDialogs } = useAppState()
  const canUseAdminOperations = useCanUseAdminOperations()

  const [filter, setFilter] = useState<ClientFilter>('all')
  const [filterOpen, setFilterOpen] = useState(false)
  const [search, setSearch] = useState('')
  const [createOpen, setCreateOpen] = useState(false)
  const [selectedClient, setSelectedClient] = useState<ServiceClientDto | null>(null)
  const [drawerTab, setDrawerTab] = useState<ClientDrawerTab>('profile')

  const [displayName, setDisplayName] = useState('')
  const [language, setLanguage] = useState('ru')
  const [phone, setPhone] = useState('')
  const [email, setEmail] = useState('')
  const [openDialogImmediately, setOpenDialogImmediately] = useState(true)

  const queryFilter: ClientQueryFilter =
    filter === 'blocked' || filter === 'restricted' ? filter : 'all'

  const clientsQuery = useQuery({
    queryKey: queryKeys.clients(activeServiceId, queryFilter),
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

  const filteredClients = useMemo(() => {
    const q = search.trim().toLowerCase()
    return clients.filter((c) => {
      if (filter === 'active' && (c.blocked || c.restricted)) return false
      if (!q) return true
      return (
        c.displayName.toLowerCase().includes(q) ||
        (c.phone ?? '').toLowerCase().includes(q) ||
        (c.email ?? '').toLowerCase().includes(q) ||
        c.clientId.toLowerCase().includes(q)
      )
    })
  }, [clients, filter, search])

  const createMutation = useMutation({
    mutationFn: async () => {
      const created = await clientsApi.createClient({
        createClientRequest: {
          displayName: displayName.trim(),
          language: language.trim() || undefined,
          phone: phone.trim() || undefined,
          email: email.trim() || undefined,
        },
      })
      let dialogCreated = false
      if (openDialogImmediately && activeServiceId) {
        try {
          await dialogsApi.createDialog({
            createDialogRequest: {
              clientId: created.id,
              serviceId: activeServiceId,
              type: 'private',
            },
          })
          dialogCreated = true
        } catch {
          // Клиент создан; ошибку создания диалога уже зафиксировал loggedFetch
        }
      }
      return { created, dialogCreated }
    },
    onSuccess: ({ created, dialogCreated }) => {
      toast.success(
        dialogCreated
          ? `Клиент ${created.displayName} создан и привязан к сервису`
          : `Клиент ${created.displayName} создан`,
      )
      setCreateOpen(false)
      setDisplayName('')
      setPhone('')
      setEmail('')
      void queryClient.invalidateQueries({ queryKey: ['clients', activeServiceId] })
      if (dialogCreated) {
        void queryClient.invalidateQueries({ queryKey: ['dialogs', activeServiceId] })
      }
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

  const handleCreate = (e: FormEvent) => {
    e.preventDefault()
    if (!displayName.trim()) return
    createMutation.mutate()
  }

  const openClientDrawer = (c: ServiceClientDto) => {
    setSelectedClient(c)
    setDrawerTab('profile')
  }

  return (
    <div className="mx-auto max-w-6xl space-y-5 p-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex flex-1 flex-wrap items-center gap-2.5 min-w-0">
          <div className="relative w-full max-w-xs">
            <Search className="pointer-events-none absolute left-3 top-2.5 h-3.5 w-3.5 text-muted" />
            <Input
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              placeholder="Имя, телефон, email или UUID…"
              className="h-8 pl-8 text-xs"
            />
          </div>

          <span className="font-mono text-[11px] text-muted tabular-nums">
            Клиентов: <span className="text-foreground">{clientsQuery.data?.total ?? 0}</span>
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

        {canUseAdminOperations && (
          <Button size="sm" disabled={!activeServiceId} onClick={() => setCreateOpen(true)}>
            <Plus className="h-3.5 w-3.5" />
            Новый клиент
          </Button>
        )}
      </div>

      {!activeServiceId ? (
        <EmptyState
          icon={<UserCheck className="h-5 w-5" />}
          title="Не выбран активный сервис"
          description="Выберите сервис в сайдбаре, чтобы увидеть привязанных клиентов."
        />
      ) : clientsQuery.isError ? (
        <Card className="p-8">
          <div className="flex flex-col items-start gap-3 sm:flex-row sm:items-center sm:justify-between">
            <div className="flex items-start gap-3">
              <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0 text-domain-danger" />
              <div>
                <p className="text-sm font-medium text-foreground">
                  Не удалось загрузить клиентов сервиса «{activeService?.name}»
                </p>
                <p className="mt-0.5 text-xs text-muted">
                  Подробности HTTP-запроса доступны в панели API Debug Log.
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
                          className="z-50 w-56 rounded-xl border border-border-strong bg-surface p-1.5 shadow-2xl animate-in fade-in-0 zoom-in-95 duration-100"
                        >
                          <div className="px-2.5 py-1.5 font-mono text-[10px] uppercase tracking-wider text-muted">
                            Фильтр по статусу
                          </div>
                          {(['all', 'active', 'blocked', 'restricted'] as ClientFilter[]).map(
                            (opt) => {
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
                            },
                          )}
                        </Popover.Content>
                      </Popover.Portal>
                    </Popover.Root>
                  </th>
                  <th className="px-4 py-3 font-medium">UUID</th>
                  <th className="px-4 py-3 font-medium">Добавлен</th>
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
                {!clientsQuery.isLoading && filteredClients.length === 0 && (
                  <tr>
                    <td colSpan={5} className="px-4 py-8 text-center text-muted">
                      {clients.length === 0
                        ? 'У сервиса пока нет клиентов'
                        : 'Клиенты по фильтру не найдены'}
                    </td>
                  </tr>
                )}
                {filteredClients.map((c) => (
                  <tr
                    key={c.clientId}
                    onClick={() => openClientDrawer(c)}
                    className="transition-colors hover:bg-subtle/60 cursor-pointer"
                  >
                    <td className="px-4 py-3">
                      <div className="flex items-center gap-3">
                        <div className="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg border border-border-strong bg-elevated font-mono text-[11px] font-semibold text-foreground">
                          {getInitials(c.displayName)}
                        </div>
                        <div className="flex items-center gap-2 min-w-0">
                          <span className="truncate font-medium text-foreground">
                            {c.displayName}
                          </span>
                          {c.language && (
                            <span className="rounded border border-border bg-subtle px-1.5 py-0.5 font-mono text-[10px] uppercase text-muted">
                              {c.language}
                            </span>
                          )}
                        </div>
                      </div>
                    </td>
                    <td className="px-4 py-3 text-secondary">
                      <div className="font-mono text-[11px] tabular-nums">{c.phone || '—'}</div>
                      {c.email && <div className="text-[11px] text-muted">{c.email}</div>}
                    </td>
                    <td className="px-4 py-3">
                      <div className="flex items-center gap-1.5">
                        {c.blocked && <Badge variant="danger">Заблокирован</Badge>}
                        {c.restricted && <Badge variant="scenario">Ограничен</Badge>}
                        {!c.blocked && !c.restricted && <Badge variant="analytics">Активен</Badge>}
                      </div>
                    </td>
                    <td className="px-4 py-3">
                      <CopyChip value={c.clientId} />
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

      <SlideOverDrawer
        open={Boolean(selectedClient)}
        onOpenChange={(o) => !o && setSelectedClient(null)}
        title={selectedClient?.displayName || 'Клиент'}
        subtitle={selectedClient?.phone || selectedClient?.email || selectedClient?.clientId}
        badge={
          selectedClient && (
            <>
              {selectedClient.blocked && <Badge variant="danger">Заблокирован</Badge>}
              {selectedClient.restricted && <Badge variant="scenario">Ограничен</Badge>}
              {!selectedClient.blocked && !selectedClient.restricted && (
                <Badge variant="analytics">Активен</Badge>
              )}
            </>
          )
        }
        headerExtra={
          <SegmentedTabs
            layoutId="client-drawer-tabs"
            value={drawerTab}
            onChange={setDrawerTab}
            options={[
              { value: 'profile', label: 'Профиль' },
              { value: 'json', label: 'JSON' },
            ]}
          />
        }
        footer={
          selectedClient && (
            <div className="flex items-center justify-between gap-2">
              <Button
                size="sm"
                variant="secondary"
                onClick={() => {
                  const id = selectedClient.clientId
                  setSelectedClient(null)
                  openClientDialogs(id)
                }}
              >
                <MessageSquare className="h-3.5 w-3.5" />
                Диалоги клиента
              </Button>
              <Button
                type="button"
                variant="ghost"
                size="sm"
                onClick={() => setSelectedClient(null)}
              >
                Закрыть
              </Button>
            </div>
          )
        }
      >
        {selectedClient && drawerTab === 'profile' && (
          <div className="space-y-5">
            <div className="flex items-center justify-between rounded-xl border border-border bg-subtle p-3.5 text-xs">
              <div>
                <div className="font-mono text-[10px] uppercase text-muted">Доступ к сервису</div>
                <div className="mt-0.5 font-medium text-foreground">
                  {selectedClient.blocked
                    ? 'Сервис не отвечает клиенту'
                    : selectedClient.restricted
                      ? 'Ограничен тарифом владельца'
                      : 'Обслуживается без ограничений'}
                </div>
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

            <div className="grid grid-cols-2 gap-3 rounded-xl border border-border bg-subtle p-3.5 text-xs">
              <div>
                <div className="font-mono text-[10px] uppercase text-muted">Телефон</div>
                <div className="mt-1 font-mono text-foreground tabular-nums">
                  {selectedClient.phone || '—'}
                </div>
              </div>
              <div>
                <div className="font-mono text-[10px] uppercase text-muted">Язык</div>
                <div className="mt-1 font-mono uppercase text-foreground">
                  {selectedClient.language || '—'}
                </div>
              </div>
              <div className="col-span-2">
                <div className="font-mono text-[10px] uppercase text-muted">Email</div>
                <div className="mt-1 font-mono text-secondary">{selectedClient.email || '—'}</div>
              </div>
              <div className="col-span-2 flex items-center justify-between gap-2 border-t border-border pt-2.5">
                <span className="font-mono text-[10px] uppercase text-muted">Client UUID</span>
                <CopyChip value={selectedClient.clientId} full />
              </div>
              <div className="col-span-2 flex items-center justify-between gap-2">
                <span className="font-mono text-[10px] uppercase text-muted">Добавлен</span>
                <span className="font-mono text-[11px] text-secondary tabular-nums">
                  {formatDateTime(selectedClient.created)}
                </span>
              </div>
            </div>
          </div>
        )}

        {selectedClient && drawerTab === 'json' && (
          <JsonViewer data={selectedClient} title="ServiceClientDto" maxHeightClass="max-h-[70vh]" />
        )}
      </SlideOverDrawer>

      <Modal
        open={createOpen}
        onOpenChange={setCreateOpen}
        title="Создать клиента"
        description="Регистрация нового клиента в системе"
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
              <Input
                value={language}
                onChange={(e) => setLanguage(e.target.value)}
                placeholder="ru"
              />
            </div>
            <div className="space-y-1.5">
              <Label>Телефон</Label>
              <Input
                value={phone}
                onChange={(e) => setPhone(e.target.value)}
                placeholder="79161234567"
              />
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
          {activeServiceId && (
            <label className="flex items-start gap-2.5 rounded-xl border border-border bg-subtle p-3 text-xs cursor-pointer">
              <input
                type="checkbox"
                checked={openDialogImmediately}
                onChange={(e) => setOpenDialogImmediately(e.target.checked)}
                className="mt-0.5 accent-foreground"
              />
              <span>
                <span className="font-medium text-foreground">
                  Сразу открыть диалог в сервисе «{activeService?.name}»
                </span>
                <span className="mt-0.5 block text-[11px] text-muted">
                  Привяжет клиента к текущему сервису, чтобы он сразу появился в списке.
                </span>
              </span>
            </label>
          )}
          <div className="flex justify-end gap-2 pt-2">
            <Button type="button" variant="ghost" onClick={() => setCreateOpen(false)}>
              Отмена
            </Button>
            <Button type="submit" disabled={createMutation.isPending}>
              {createMutation.isPending ? 'Создание…' : 'Создать'}
            </Button>
          </div>
        </form>
      </Modal>
    </div>
  )
}
