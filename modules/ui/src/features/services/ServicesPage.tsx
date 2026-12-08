import { useMutation, useQueries, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  Boxes,
  Check,
  Filter,
  GitBranch,
  MessageSquare,
  Plus,
  Radio,
  Trash2,
  UserCheck,
  X,
} from 'lucide-react'
import { Popover } from 'radix-ui'
import { useEffect, useMemo, useState, type FormEvent } from 'react'
import type { ServiceDto } from 's1-ui-api'
import {
  Badge,
  Button,
  Card,
  ConfirmDialog,
  CopyChip,
  EmptyState,
  Input,
  JsonViewer,
  Label,
  Modal,
  SegmentedTabs,
  SlideOverDrawer,
  StatusDot,
  Textarea,
} from '@/components/ui'
import { channelsApi, ownersApi, servicesApi } from '@/lib/api'
import { useAppState } from '@/lib/app-state'
import { queryKeys } from '@/lib/query-keys'
import { cn, formatDateTime, hasOwnerName, ownerLabel, ownerName, shortUuid } from '@/lib/utils'
import { toast } from 'sonner'

import { SalesSettings } from './SalesSettings'

type ServiceDrawerTab = 'overview' | 'channels' | 'sales' | 'json'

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
  const [drawerTab, setDrawerTab] = useState<ServiceDrawerTab>('overview')
  const [confirmDeleteOpen, setConfirmDeleteOpen] = useState(false)

  const [formOwnerId, setFormOwnerId] = useState('')
  const [formName, setFormName] = useState('')
  const [formDesc, setFormDesc] = useState('')

  const [editName, setEditName] = useState('')
  const [editDesc, setEditDesc] = useState('')

  const ownersQuery = useQuery({
    queryKey: queryKeys.owners(),
    queryFn: () => ownersApi.listOwners({ page: 0, size: 100 }),
  })

  const servicesQuery = useQuery({
    queryKey: queryKeys.services(ownerFilter),
    queryFn: () =>
      servicesApi.listServices({
        ownerId: ownerFilter || undefined,
        page: 0,
        size: 100,
      }),
  })

  const owners = ownersQuery.data?.items ?? []
  const services = servicesQuery.data?.items ?? []
  const ownerMap = useMemo(() => new Map(owners.map((o) => [o.id, o])), [owners])
  const filteredOwner = ownerFilter ? ownerMap.get(ownerFilter) : undefined

  const channelQueries = useQueries({
    queries: services.map((svc) => ({
      queryKey: queryKeys.channels(svc.id),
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
    onSuccess: (_data, deletedId) => {
      toast.success('Сервис удалён')
      setConfirmDeleteOpen(false)
      setSelectedService(null)
      if (activeServiceId === deletedId) {
        setActiveServiceId('')
      }
      void queryClient.invalidateQueries({ queryKey: ['services'] })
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
    setDrawerTab('overview')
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
            Сервисов:{' '}
            <span className="font-mono text-foreground tabular-nums">{services.length}</span>
          </span>
          {filteredOwner && (
            <button
              type="button"
              onClick={() => setOwnerFilter('')}
              className="inline-flex items-center gap-1 rounded-full border border-border-strong bg-elevated px-2.5 py-0.5 text-[11px] text-foreground transition-colors hover:border-foreground/40 cursor-pointer"
            >
              <span>{ownerName(filteredOwner)}</span>
              <X className="h-3 w-3 text-muted" />
            </button>
          )}
        </div>

        <Button onClick={openCreate} size="sm">
          <Plus className="h-3.5 w-3.5" />
          Новый сервис
        </Button>
      </div>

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
                        className="z-50 w-64 rounded-xl border border-border-strong bg-surface p-1.5 shadow-2xl animate-in fade-in-0 zoom-in-95 duration-100"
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
                        <div className="max-h-56 space-y-0.5 overflow-y-auto">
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
                                  <div className="truncate">{ownerName(o)}</div>
                                  {hasOwnerName(o) && (
                                    <div className="truncate font-mono text-[10px] text-muted">
                                      {o.email}
                                    </div>
                                  )}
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
                    {ownerFilter ? 'У выбранного владельца нет сервисов' : 'Сервисов пока нет'}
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
                        {isActive && <Badge variant="ui">Активный</Badge>}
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
                          <div className="font-medium text-foreground">{ownerName(owner)}</div>
                          {hasOwnerName(owner) && (
                            <div className="font-mono text-[11px] text-muted">{owner.email}</div>
                          )}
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
                            <Badge key={ch.id} variant="analytics">
                              <StatusDot
                                tone={ch.status === 'active' ? 'analytics' : 'muted'}
                                className="h-1.5 w-1.5"
                              />
                              {ch.botUsername ? `@${ch.botUsername}` : ch.platform}
                            </Badge>
                          ))}
                        </div>
                      )}
                    </td>
                    <td className="px-4 py-3">
                      <CopyChip value={svc.id} />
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

      <SlideOverDrawer
        open={Boolean(selectedService)}
        onOpenChange={(o) => !o && setSelectedService(null)}
        title={selectedService?.name || 'Сервис'}
        subtitle={
          selectedOwner
            ? ownerName(selectedOwner)
            : selectedService?.id
        }
        badge={
          selectedService?.id === activeServiceId ? (
            <Badge variant="ui">Активный контекст</Badge>
          ) : undefined
        }
        headerExtra={
          <SegmentedTabs
            layoutId="service-drawer-tabs"
            value={drawerTab}
            onChange={setDrawerTab}
            options={[
              { value: 'overview', label: 'Обзор' },
              { value: 'channels', label: 'Каналы', badge: selectedChannels.length },
              { value: 'sales', label: 'Оплата' },
              { value: 'json', label: 'JSON' },
            ]}
          />
        }
        footer={
          selectedService && (
            <div className="flex items-center justify-between gap-2">
              <Button
                type="button"
                variant="danger"
                size="sm"
                onClick={() => setConfirmDeleteOpen(true)}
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
          )
        }
      >
        {selectedService && drawerTab === 'overview' && (
          <div className="space-y-5">
            <div className="flex flex-wrap items-center gap-2">
              {selectedService.id !== activeServiceId && (
                <Button
                  size="sm"
                  onClick={() => {
                    setActiveServiceId(selectedService.id)
                    toast.success(`Активный сервис: ${selectedService.name}`)
                  }}
                >
                  Сделать активным
                </Button>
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
              <Button
                size="sm"
                variant="secondary"
                onClick={() => {
                  const id = selectedService.id
                  setSelectedService(null)
                  selectServiceAndGo(id, 'scenarios')
                }}
              >
                <GitBranch className="h-3.5 w-3.5" />
                Сценарии
              </Button>
            </div>

            <div className="grid grid-cols-2 gap-3 rounded-xl border border-border bg-subtle p-3.5 text-xs">
              <div className="col-span-2 flex items-center justify-between gap-2">
                <span className="font-mono text-[10px] uppercase text-muted">Service UUID</span>
                <CopyChip value={selectedService.id} full />
              </div>
              <div>
                <div className="font-mono text-[10px] uppercase text-muted">Владелец</div>
                <div className="mt-1 font-medium text-foreground">
                  {selectedOwner ? ownerName(selectedOwner) : shortUuid(selectedService.ownerId)}
                </div>
              </div>
              <div>
                <div className="font-mono text-[10px] uppercase text-muted">Создан</div>
                <div className="mt-1 font-mono text-[11px] text-secondary tabular-nums">
                  {formatDateTime(selectedService.created)}
                </div>
              </div>
            </div>

            <form onSubmit={handleEditSubmit} className="space-y-3 border-t border-border pt-4">
              <div className="font-mono text-[10px] uppercase tracking-wider text-muted">
                Параметры сервиса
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
          </div>
        )}

        {selectedService && drawerTab === 'channels' && (
          <div className="space-y-3">
            {selectedChannels.length === 0 ? (
              <EmptyState
                icon={<Boxes className="h-4 w-4" />}
                title="Каналов пока нет"
                description="Подключите Telegram, VK, WhatsApp или MAX в разделе каналов этого сервиса."
                action={
                  <Button
                    size="sm"
                    onClick={() => {
                      const id = selectedService.id
                      setSelectedService(null)
                      selectServiceAndGo(id, 'channels')
                    }}
                  >
                    Перейти к каналам
                  </Button>
                }
              />
            ) : (
              <>
                <div className="space-y-2">
                  {selectedChannels.map((ch) => (
                    <div
                      key={ch.id}
                      className="flex items-center justify-between rounded-xl border border-border bg-subtle px-3.5 py-2.5 text-xs"
                    >
                      <div className="flex items-center gap-2.5 min-w-0">
                        <StatusDot tone={ch.status === 'active' ? 'analytics' : 'muted'} />
                        <div className="min-w-0">
                          <div className="truncate font-medium text-foreground">
                            {ch.botUsername ? `@${ch.botUsername}` : ch.platform}
                          </div>
                          <div className="font-mono text-[10px] text-muted">
                            {ch.platform.toUpperCase()} · {shortUuid(ch.id)}
                          </div>
                        </div>
                      </div>
                      <Badge variant={ch.status === 'active' ? 'analytics' : 'default'}>
                        {ch.status === 'active' ? 'Активен' : 'Отключён'}
                      </Badge>
                    </div>
                  ))}
                </div>
                <Button
                  size="sm"
                  variant="secondary"
                  className="w-full"
                  onClick={() => {
                    const id = selectedService.id
                    setSelectedService(null)
                    selectServiceAndGo(id, 'channels')
                  }}
                >
                  Управлять каналами →
                </Button>
              </>
            )}
          </div>
        )}

        {selectedService && drawerTab === 'sales' && <SalesSettings key={selectedService.id} serviceId={selectedService.id} />}

        {selectedService && drawerTab === 'json' && (
          <JsonViewer data={selectedService} title="ServiceDto" maxHeightClass="max-h-[70vh]" />
        )}
      </SlideOverDrawer>

      <ConfirmDialog
        open={confirmDeleteOpen}
        onOpenChange={setConfirmDeleteOpen}
        title="Удалить сервис?"
        description={`Сервис «${selectedService?.name ?? ''}» будет удалён без возможности восстановления.`}
        confirmLabel="Удалить сервис"
        pending={deleteMutation.isPending}
        onConfirm={() => {
          if (selectedService) deleteMutation.mutate(selectedService.id)
        }}
      />

      <Modal
        open={createOpen}
        onOpenChange={setCreateOpen}
        title="Новый сервис"
        description="Регистрация нового сервиса на платформе"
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
                  {ownerLabel(o)}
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
