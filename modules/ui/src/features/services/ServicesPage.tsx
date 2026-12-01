import { useMutation, useQueries, useQuery, useQueryClient } from '@tanstack/react-query'
import { Check, Copy, Filter, MessageSquare, Plus, Radio, Trash2, UserCheck, X } from 'lucide-react'
import { Popover } from 'radix-ui'
import { useEffect, useState, type FormEvent } from 'react'
import type { ServiceDto } from 's1-ui-api'
import { Badge, Button, Card, Input, JsonViewer, Label, Modal, StatusDot, Textarea } from '@/components/ui'
import { channelsApi, ownersApi, servicesApi } from '@/lib/api'
import { useAppState } from '@/lib/app-state'
import { cn, formatDateTime, shortUuid } from '@/lib/utils'
import { toast } from 'sonner'

export function ServicesPage() {
  const queryClient = useQueryClient()
  const {
    activeServiceId,
    setActiveServiceId,
    selectServiceAndGo,
    inspectServiceId,
    clearInspectServiceId,
  } = useAppState()

  const [ownerFilter, setOwnerFilter] = useState('')
  const [filterOpen, setFilterOpen] = useState(false)
  const [createOpen, setCreateOpen] = useState(false)
  const [selectedService, setSelectedService] = useState<ServiceDto | null>(null)
  const [copiedId, setCopiedId] = useState<string | null>(null)

  const [formOwnerId, setFormOwnerId] = useState('')
  const [formName, setFormName] = useState('')
  const [formDesc, setFormDesc] = useState('')

  const [editName, setEditName] = useState('')
  const [editDesc, setEditDesc] = useState('')

  const ownersQuery = useQuery({
    queryKey: ['owners'],
    queryFn: () => ownersApi.listOwners({ page: 0, size: 100 }),
  })

  const servicesQuery = useQuery({
    queryKey: ['services', ownerFilter],
    queryFn: () =>
      servicesApi.listServices({
        ownerId: ownerFilter || undefined,
        page: 0,
        size: 100,
      }),
  })

  const owners = ownersQuery.data?.items ?? []
  const services = servicesQuery.data?.items ?? []
  const ownerMap = new Map(owners.map((o) => [o.id, o]))
  const filteredOwner = ownerFilter ? ownerMap.get(ownerFilter) : undefined

  const channelQueries = useQueries({
    queries: services.map((svc) => ({
      queryKey: ['channels', svc.id],
      queryFn: () => channelsApi.listChannels({ serviceId: svc.id, page: 0, size: 50 }),
      staleTime: 30_000,
    })),
  })

  const channelsByService = new Map(
    services.map((svc, idx) => [svc.id, channelQueries[idx]?.data?.items ?? []]),
  )

  const createMutation = useMutation({
    mutationFn: () =>
      servicesApi.createService({
        createServiceRequest: {
          ownerId: formOwnerId,
          name: formName.trim(),
          description: formDesc.trim() || undefined,
        },
      }),
    onSuccess: (created) => {
      toast.success(`Сервис «${created.name}» создан`)
      setCreateOpen(false)
      setFormName('')
      setFormDesc('')
      setActiveServiceId(created.id)
      void queryClient.invalidateQueries({ queryKey: ['services'] })
    },
  })

  const updateMutation = useMutation({
    mutationFn: () =>
      servicesApi.updateService({
        updateServiceRequest: {
          id: selectedService!.id,
          name: editName.trim(),
          description: editDesc.trim() || undefined,
        },
      }),
    onSuccess: (updated) => {
      toast.success(`Сервис «${updated.name}» обновлён`)
      setSelectedService(updated)
      void queryClient.invalidateQueries({ queryKey: ['services'] })
    },
  })

  const deleteMutation = useMutation({
    mutationFn: (id: string) => servicesApi.deleteService({ id }),
    onSuccess: () => {
      window.location.reload()
    },
  })

  const openCreate = () => {
    setFormOwnerId(ownerFilter || owners[0]?.id || '')
    setFormName('')
    setFormDesc('')
    setCreateOpen(true)
  }

  const openServiceDetails = (svc: ServiceDto) => {
    setSelectedService(svc)
    setEditName(svc.name)
    setEditDesc(svc.description || '')
  }

  useEffect(() => {
    if (!inspectServiceId || services.length === 0) return
    const target = services.find((s) => s.id === inspectServiceId)
    if (target) {
      openServiceDetails(target)
      clearInspectServiceId()
    }
  }, [inspectServiceId, services, clearInspectServiceId])

  const handleCopy = async (id: string) => {
    await navigator.clipboard.writeText(id)
    setCopiedId(id)
    setTimeout(() => setCopiedId(null), 1400)
  }

  const handleCreateSubmit = (e: FormEvent) => {
    e.preventDefault()
    if (!formOwnerId || !formName.trim()) return
    createMutation.mutate()
  }

  const handleEditSubmit = (e: FormEvent) => {
    e.preventDefault()
    if (!selectedService || !editName.trim()) return
    updateMutation.mutate()
  }

  const selectedChannels = selectedService
    ? (channelsByService.get(selectedService.id) ?? [])
    : []
  const selectedOwner = selectedService ? ownerMap.get(selectedService.ownerId) : undefined

  return (
    <div className="mx-auto max-w-6xl space-y-5 p-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex items-center gap-2.5 text-xs text-muted">
          <span>
            Сервисов: <span className="font-mono text-foreground">{services.length}</span>
          </span>
          {filteredOwner && (
            <button
              type="button"
              onClick={() => setOwnerFilter('')}
              className="inline-flex items-center gap-1 rounded-full border border-border-strong bg-elevated px-2.5 py-0.5 text-[11px] text-foreground transition-colors hover:border-foreground/40 cursor-pointer"
            >
              <span>@{filteredOwner.username}</span>
              <X className="h-3 w-3 text-muted" />
            </button>
          )}
        </div>

        <Button onClick={openCreate} size="sm">
          <Plus className="h-3.5 w-3.5" />
          Новый сервис
        </Button>
      </div>

      {/* Registry Table */}
      <Card className="overflow-hidden">
        <div className="overflow-x-auto">
          <table className="w-full text-left text-xs">
            <thead className="border-b border-border bg-subtle font-mono text-[10px] uppercase tracking-wider text-muted">
              <tr>
                <th className="px-4 py-3 font-medium">Сервис</th>
                <th className="px-4 py-3 font-medium">
                  <Popover.Root open={filterOpen} onOpenChange={setFilterOpen}>
                    <Popover.Trigger asChild>
                      <button
                        type="button"
                        className={cn(
                          'inline-flex items-center gap-1.5 uppercase tracking-wider transition-colors hover:text-foreground cursor-pointer',
                          ownerFilter ? 'text-foreground' : 'text-muted',
                        )}
                      >
                        <span>Владелец</span>
                        <Filter
                          className={cn(
                            'h-3 w-3',
                            ownerFilter ? 'fill-foreground text-foreground' : 'text-muted',
                          )}
                        />
                      </button>
                    </Popover.Trigger>
                    <Popover.Portal>
                      <Popover.Content
                        align="start"
                        sideOffset={6}
                        className="z-50 w-64 rounded-xl border border-border-strong bg-surface p-1.5 shadow-xl animate-in fade-in-0 zoom-in-95 duration-100"
                      >
                        <div className="px-2.5 py-1.5 font-mono text-[10px] uppercase tracking-wider text-muted">
                          Фильтр по владельцу
                        </div>
                        <button
                          type="button"
                          onClick={() => {
                            setOwnerFilter('')
                            setFilterOpen(false)
                          }}
                          className={cn(
                            'flex w-full items-center justify-between rounded-lg px-2.5 py-1.5 text-left text-xs transition-colors cursor-pointer',
                            !ownerFilter
                              ? 'bg-elevated font-medium text-foreground'
                              : 'text-secondary hover:bg-subtle hover:text-foreground',
                          )}
                        >
                          <span>Все владельцы</span>
                          {!ownerFilter && <Check className="h-3.5 w-3.5" />}
                        </button>
                        <div className="my-1 border-t border-border" />
                        <div className="max-h-56 overflow-y-auto space-y-0.5">
                          {owners.map((o) => {
                            const active = ownerFilter === o.id
                            return (
                              <button
                                key={o.id}
                                type="button"
                                onClick={() => {
                                  setOwnerFilter(o.id)
                                  setFilterOpen(false)
                                }}
                                className={cn(
                                  'flex w-full items-center justify-between gap-2 rounded-lg px-2.5 py-1.5 text-left text-xs transition-colors cursor-pointer',
                                  active
                                    ? 'bg-elevated font-medium text-foreground'
                                    : 'text-secondary hover:bg-subtle hover:text-foreground',
                                )}
                              >
                                <div className="min-w-0">
                                  <div className="truncate">
                                    {o.firstName} {o.lastName}
                                  </div>
                                  <div className="truncate font-mono text-[10px] text-muted">
                                    @{o.username}
                                  </div>
                                </div>
                                {active && <Check className="h-3.5 w-3.5 shrink-0" />}
                              </button>
                            )
                          })}
                        </div>
                      </Popover.Content>
                    </Popover.Portal>
                  </Popover.Root>
                </th>
                <th className="px-4 py-3 font-medium">Каналы</th>
                <th className="px-4 py-3 font-medium">UUID</th>
                <th className="px-4 py-3 font-medium">Создан</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-border">
              {servicesQuery.isLoading && (
                <tr>
                  <td colSpan={5} className="px-4 py-8 text-center text-muted">
                    Загрузка сервисов…
                  </td>
                </tr>
              )}
              {!servicesQuery.isLoading && services.length === 0 && (
                <tr>
                  <td colSpan={5} className="px-4 py-8 text-center text-muted">
                    Сервисов нет
                  </td>
                </tr>
              )}
              {services.map((svc) => {
                const isActive = svc.id === activeServiceId
                const owner = ownerMap.get(svc.ownerId)
                const channels = channelsByService.get(svc.id) ?? []
                return (
                  <tr
                    key={svc.id}
                    onClick={() => openServiceDetails(svc)}
                    className="transition-colors hover:bg-subtle/60 cursor-pointer"
                  >
                    <td className="px-4 py-3">
                      <div className="flex items-center gap-2">
                        <span className="font-medium text-foreground">{svc.name}</span>
                        {isActive && <Badge variant="inverted">Активный</Badge>}
                      </div>
                      {svc.description && (
                        <p className="mt-0.5 max-w-md truncate text-[11px] text-muted">
                          {svc.description}
                        </p>
                      )}
                    </td>
                    <td className="px-4 py-3">
                      {owner ? (
                        <div>
                          <div className="font-medium text-foreground">
                            {owner.firstName} {owner.lastName}
                          </div>
                          <div className="font-mono text-[11px] text-muted">@{owner.username}</div>
                        </div>
                      ) : (
                        <span className="font-mono text-[11px] text-muted">
                          {shortUuid(svc.ownerId)}
                        </span>
                      )}
                    </td>
                    <td className="px-4 py-3">
                      {channels.length === 0 ? (
                        <span className="text-[11px] text-muted">—</span>
                      ) : (
                        <div className="flex flex-wrap gap-1.5">
                          {channels.map((ch) => (
                            <Badge key={ch.id} variant="platform">
                              {ch.botUsername ? `@${ch.botUsername}` : ch.platform}
                            </Badge>
                          ))}
                        </div>
                      )}
                    </td>
                    <td className="px-4 py-3 font-mono text-[11px] text-muted">
                      <button
                        type="button"
                        onClick={(e) => {
                          e.stopPropagation()
                          void handleCopy(svc.id)
                        }}
                        className="inline-flex items-center gap-1 hover:text-foreground cursor-pointer"
                      >
                        {copiedId === svc.id ? (
                          <Check className="h-3 w-3 text-domain-analytics" />
                        ) : (
                          <Copy className="h-3 w-3" />
                        )}
                        {shortUuid(svc.id)}
                      </button>
                    </td>
                    <td className="px-4 py-3 font-mono text-[11px] text-muted tabular-nums whitespace-nowrap">
                      {formatDateTime(svc.created)}
                    </td>
                  </tr>
                )
              })}
            </tbody>
          </table>
        </div>
      </Card>

      {/* Service Details & Settings Modal */}
      <Modal
        open={Boolean(selectedService)}
        onOpenChange={(o) => !o && setSelectedService(null)}
        title={selectedService?.name || 'Сервис'}
        description={
          selectedOwner
            ? `Владелец: ${selectedOwner.firstName} ${selectedOwner.lastName} (@${selectedOwner.username})`
            : selectedService?.id
        }
        className="max-w-xl max-h-[85vh] overflow-y-auto"
      >
        {selectedService && (
          <div className="space-y-5">
            <div className="flex flex-wrap items-center gap-2">
              {selectedService.id !== activeServiceId ? (
                <Button
                  size="sm"
                  onClick={() => {
                    setActiveServiceId(selectedService.id)
                    toast.success(`Активный сервис: ${selectedService.name}`)
                  }}
                >
                  Сделать активным
                </Button>
              ) : (
                <Badge variant="inverted" className="h-8 px-3 text-xs">
                  Активный сервис
                </Badge>
              )}
              <Button
                size="sm"
                variant="secondary"
                onClick={() => {
                  const id = selectedService.id
                  setSelectedService(null)
                  selectServiceAndGo(id, 'channels')
                }}
              >
                <Radio className="h-3.5 w-3.5" />
                Каналы ({selectedChannels.length})
              </Button>
              <Button
                size="sm"
                variant="secondary"
                onClick={() => {
                  const id = selectedService.id
                  setSelectedService(null)
                  selectServiceAndGo(id, 'clients')
                }}
              >
                <UserCheck className="h-3.5 w-3.5" />
                Клиенты
              </Button>
              <Button
                size="sm"
                variant="secondary"
                onClick={() => {
                  const id = selectedService.id
                  setSelectedService(null)
                  selectServiceAndGo(id, 'dialogs')
                }}
              >
                <MessageSquare className="h-3.5 w-3.5" />
                Диалоги
              </Button>
            </div>

            <div className="space-y-2">
              <div className="font-mono text-[10px] uppercase tracking-wider text-muted">
                Подключённые каналы
              </div>
              {selectedChannels.length === 0 ? (
                <p className="rounded-lg border border-border bg-subtle px-3 py-2.5 text-xs text-muted">
                  Каналов пока нет
                </p>
              ) : (
                <div className="space-y-1.5">
                  {selectedChannels.map((ch) => (
                    <div
                      key={ch.id}
                      className="flex items-center justify-between rounded-lg border border-border bg-subtle px-3 py-2 text-xs"
                    >
                      <div className="flex items-center gap-2">
                        <StatusDot tone={ch.status === 'active' ? 'analytics' : 'muted'} />
                        <span className="font-medium text-foreground">
                          {ch.botUsername ? `@${ch.botUsername}` : ch.platform}
                        </span>
                        <Badge variant="platform">{ch.platform.toUpperCase()}</Badge>
                      </div>
                      <span className="font-mono text-[11px] text-muted">{ch.status}</span>
                    </div>
                  ))}
                </div>
              )}
            </div>

            <form onSubmit={handleEditSubmit} className="space-y-3 border-t border-border pt-4">
              <div className="font-mono text-[10px] uppercase tracking-wider text-muted">
                Настройки сервиса
              </div>
              <div className="space-y-1.5">
                <Label>Название</Label>
                <Input required value={editName} onChange={(e) => setEditName(e.target.value)} />
              </div>
              <div className="space-y-1.5">
                <Label>Описание</Label>
                <Textarea value={editDesc} onChange={(e) => setEditDesc(e.target.value)} />
              </div>
              <div className="flex justify-end">
                <Button type="submit" size="sm" disabled={updateMutation.isPending}>
                  {updateMutation.isPending ? 'Сохранение…' : 'Сохранить изменения'}
                </Button>
              </div>
            </form>

            <JsonViewer data={selectedService} title="ServiceDto" />

            <div className="flex justify-between border-t border-border pt-3">
              <Button
                type="button"
                variant="danger"
                size="sm"
                disabled={deleteMutation.isPending}
                onClick={() => deleteMutation.mutate(selectedService.id)}
              >
                <Trash2 className="h-3.5 w-3.5" />
                Удалить сервис
              </Button>
              <Button
                type="button"
                variant="ghost"
                size="sm"
                onClick={() => setSelectedService(null)}
              >
                Закрыть
              </Button>
            </div>
          </div>
        )}
      </Modal>

      {/* Create Service Modal */}
      <Modal
        open={createOpen}
        onOpenChange={setCreateOpen}
        title="Новый сервис"
        description="POST /api/owners/service"
      >
        <form onSubmit={handleCreateSubmit} className="space-y-4">
          <div className="space-y-1.5">
            <Label>Владелец</Label>
            <select
              required
              value={formOwnerId}
              onChange={(e) => setFormOwnerId(e.target.value)}
              className="flex h-9 w-full rounded-lg border border-border-strong bg-background px-3 text-sm text-foreground focus:outline-none"
            >
              {owners.map((o) => (
                <option key={o.id} value={o.id}>
                  {o.firstName} {o.lastName} (@{o.username})
                </option>
              ))}
            </select>
          </div>
          <div className="space-y-1.5">
            <Label>Название</Label>
            <Input
              required
              value={formName}
              onChange={(e) => setFormName(e.target.value)}
              placeholder="Например, Дед Мороз"
            />
          </div>
          <div className="space-y-1.5">
            <Label>Описание</Label>
            <Textarea
              value={formDesc}
              onChange={(e) => setFormDesc(e.target.value)}
              placeholder="Краткое описание сервиса"
            />
          </div>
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
