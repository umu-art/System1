import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Boxes, Plus, Search, Trash2, Users } from 'lucide-react'
import { useMemo, useState, type FormEvent } from 'react'
import type { OwnerDto, ServiceDto } from 's1-ui-api'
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
  Textarea,
} from '@/components/ui'
import { ownersApi, servicesApi } from '@/lib/api'
import { useAppState } from '@/lib/app-state'
import { queryKeys } from '@/lib/query-keys'
import { formatDateTime, getInitials } from '@/lib/utils'
import { toast } from 'sonner'

type OwnerDrawerTab = 'profile' | 'services' | 'json'

export function OwnersPage() {
  const queryClient = useQueryClient()
  const { activeServiceId, openService } = useAppState()

  const [search, setSearch] = useState('')
  const [createOpen, setCreateOpen] = useState(false)
  const [selectedOwner, setSelectedOwner] = useState<OwnerDto | null>(null)
  const [drawerTab, setDrawerTab] = useState<OwnerDrawerTab>('profile')
  const [confirmDeleteOpen, setConfirmDeleteOpen] = useState(false)
  const [createSvcOwner, setCreateSvcOwner] = useState<OwnerDto | null>(null)

  const [username, setUsername] = useState('')
  const [firstName, setFirstName] = useState('')
  const [lastName, setLastName] = useState('')
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')

  const [editFirstName, setEditFirstName] = useState('')
  const [editLastName, setEditLastName] = useState('')

  const [svcName, setSvcName] = useState('')
  const [svcDesc, setSvcDesc] = useState('')

  const ownersQuery = useQuery({
    queryKey: queryKeys.owners(),
    queryFn: () => ownersApi.listOwners({ page: 0, size: 100 }),
  })

  const servicesQuery = useQuery({
    queryKey: queryKeys.services(),
    queryFn: () => servicesApi.listServices({ page: 0, size: 100 }),
  })

  const owners = ownersQuery.data?.items ?? []
  const allServices = servicesQuery.data?.items ?? []

  const servicesByOwner = useMemo(() => {
    const map = new Map<string, ServiceDto[]>()
    for (const svc of allServices) {
      const list = map.get(svc.ownerId) ?? []
      list.push(svc)
      map.set(svc.ownerId, list)
    }
    return map
  }, [allServices])

  const filteredOwners = useMemo(() => {
    const q = search.trim().toLowerCase()
    if (!q) return owners
    return owners.filter(
      (o) =>
        `${o.firstName} ${o.lastName}`.toLowerCase().includes(q) ||
        o.username.toLowerCase().includes(q) ||
        o.email.toLowerCase().includes(q) ||
        o.id.toLowerCase().includes(q),
    )
  }, [owners, search])

  const createMutation = useMutation({
    mutationFn: () =>
      ownersApi.createOwner({
        createOwnerRequest: {
          username: username.trim(),
          firstName: firstName.trim(),
          lastName: lastName.trim(),
          email: email.trim(),
          password,
        },
      }),
    onSuccess: (created) => {
      toast.success(`Владелец @${created.username} зарегистрирован`)
      setCreateOpen(false)
      setUsername('')
      setFirstName('')
      setLastName('')
      setEmail('')
      setPassword('')
      void queryClient.invalidateQueries({ queryKey: ['owners'] })
    },
  })

  const updateMutation = useMutation({
    mutationFn: () =>
      ownersApi.updateOwner({
        updateOwnerRequest: {
          id: selectedOwner!.id,
          firstName: editFirstName.trim(),
          lastName: editLastName.trim(),
        },
      }),
    onSuccess: (updated) => {
      toast.success('Данные владельца обновлены')
      setSelectedOwner(updated)
      void queryClient.invalidateQueries({ queryKey: ['owners'] })
    },
  })

  const deleteMutation = useMutation({
    mutationFn: (id: string) => ownersApi.deleteOwner({ id }),
    onSuccess: () => {
      toast.success('Владелец и его сервисы удалены')
      setConfirmDeleteOpen(false)
      setSelectedOwner(null)
      void queryClient.invalidateQueries({ queryKey: ['owners'] })
      void queryClient.invalidateQueries({ queryKey: ['services'] })
    },
  })

  const createServiceMutation = useMutation({
    mutationFn: () =>
      servicesApi.createService({
        createServiceRequest: {
          ownerId: createSvcOwner!.id,
          name: svcName.trim(),
          description: svcDesc.trim() || undefined,
        },
      }),
    onSuccess: (created) => {
      toast.success(`Сервис «${created.name}» создан`)
      setCreateSvcOwner(null)
      setSvcName('')
      setSvcDesc('')
      void queryClient.invalidateQueries({ queryKey: ['services'] })
    },
  })

  const openOwnerDetails = (owner: OwnerDto) => {
    setSelectedOwner(owner)
    setDrawerTab('profile')
    setEditFirstName(owner.firstName)
    setEditLastName(owner.lastName)
  }

  const handleCreate = (e: FormEvent) => {
    e.preventDefault()
    createMutation.mutate()
  }

  const handleUpdate = (e: FormEvent) => {
    e.preventDefault()
    if (!selectedOwner || !editFirstName.trim() || !editLastName.trim()) return
    updateMutation.mutate()
  }

  const handleCreateService = (e: FormEvent) => {
    e.preventDefault()
    if (!createSvcOwner || !svcName.trim()) return
    createServiceMutation.mutate()
  }

  const selectedOwnerServices = selectedOwner
    ? (servicesByOwner.get(selectedOwner.id) ?? [])
    : []

  return (
    <div className="mx-auto max-w-6xl space-y-5 p-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex flex-1 flex-wrap items-center gap-3 min-w-0">
          <div className="relative w-full max-w-xs">
            <Search className="pointer-events-none absolute left-3 top-2.5 h-3.5 w-3.5 text-muted" />
            <Input
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              placeholder="Поиск по имени, @логину, email, UUID…"
              className="h-8 pl-8 text-xs"
            />
          </div>
          <p className="font-mono text-[11px] text-muted tabular-nums">
            Владельцев: <span className="text-foreground">{filteredOwners.length}</span>
            {' · '}
            Сервисов: <span className="text-foreground">{allServices.length}</span>
          </p>
        </div>

        <Button size="sm" onClick={() => setCreateOpen(true)}>
          <Plus className="h-3.5 w-3.5" />
          Новый владелец
        </Button>
      </div>

      {!ownersQuery.isLoading && filteredOwners.length === 0 ? (
        <EmptyState
          icon={<Users className="h-5 w-5" />}
          title={owners.length === 0 ? 'Владельцев пока нет' : 'Владельцы не найдены'}
          description={
            owners.length === 0
              ? 'Зарегистрируйте первого владельца для создания сервисов.'
              : 'Измените поисковый запрос.'
          }
          action={
            owners.length === 0 ? (
              <Button size="sm" onClick={() => setCreateOpen(true)}>
                <Plus className="h-3.5 w-3.5" />
                Новый владелец
              </Button>
            ) : (
              <Button size="sm" variant="secondary" onClick={() => setSearch('')}>
                Сбросить поиск
              </Button>
            )
          }
        />
      ) : (
        <Card className="overflow-hidden">
          <div className="overflow-x-auto">
            <table className="w-full text-left text-xs">
              <thead className="border-b border-border bg-subtle font-mono text-[10px] uppercase tracking-wider text-muted">
                <tr>
                  <th className="px-4 py-3 font-medium">Владелец</th>
                  <th className="px-4 py-3 font-medium">Сервисы</th>
                  <th className="px-4 py-3 font-medium">UUID</th>
                  <th className="px-4 py-3 font-medium">Создан</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-border">
                {ownersQuery.isLoading && (
                  <tr>
                    <td colSpan={4} className="px-4 py-8 text-center text-muted">
                      Загрузка владельцев…
                    </td>
                  </tr>
                )}
                {filteredOwners.map((owner) => {
                  const ownerServices = servicesByOwner.get(owner.id) ?? []
                  return (
                    <tr
                      key={owner.id}
                      onClick={() => openOwnerDetails(owner)}
                      className="transition-colors hover:bg-subtle/60 cursor-pointer"
                    >
                      <td className="px-4 py-3">
                        <div className="flex items-center gap-3">
                          <div className="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg border border-border-strong bg-elevated font-mono text-[11px] font-semibold text-foreground">
                            {getInitials(owner.firstName, owner.lastName, owner.username)}
                          </div>
                          <div className="min-w-0">
                            <div className="truncate font-medium text-foreground">
                              {owner.firstName} {owner.lastName}
                            </div>
                            <div className="mt-0.5 truncate font-mono text-[11px] text-muted">
                              @{owner.username} · {owner.email}
                            </div>
                          </div>
                        </div>
                      </td>
                      <td className="px-4 py-3">
                        <div className="flex flex-wrap items-center gap-1.5">
                          {ownerServices.map((svc) => (
                            <button
                              key={svc.id}
                              type="button"
                              onClick={(e) => {
                                e.stopPropagation()
                                openService(svc.id)
                              }}
                              className="inline-flex items-center gap-1.5 rounded-md border border-border-strong bg-elevated px-2 py-1 text-[11px] font-medium text-foreground transition-colors hover:border-foreground/40 cursor-pointer"
                            >
                              <Boxes className="h-3 w-3 text-muted" />
                              <span className="max-w-[180px] truncate">{svc.name}</span>
                              {svc.id === activeServiceId && (
                                <span className="h-1.5 w-1.5 rounded-full bg-domain-analytics" />
                              )}
                            </button>
                          ))}
                          <button
                            type="button"
                            title="Создать сервис для владельца"
                            onClick={(e) => {
                              e.stopPropagation()
                              setCreateSvcOwner(owner)
                              setSvcName('')
                              setSvcDesc('')
                            }}
                            className="inline-flex h-6 w-6 items-center justify-center rounded-md border border-dashed border-border-strong text-muted transition-colors hover:border-foreground/40 hover:text-foreground cursor-pointer"
                          >
                            <Plus className="h-3 w-3" />
                          </button>
                        </div>
                      </td>
                      <td className="px-4 py-3">
                        <CopyChip value={owner.id} />
                      </td>
                      <td className="px-4 py-3 font-mono text-[11px] text-muted tabular-nums whitespace-nowrap">
                        {formatDateTime(owner.created)}
                      </td>
                    </tr>
                  )
                })}
              </tbody>
            </table>
          </div>
        </Card>
      )}

      <SlideOverDrawer
        open={Boolean(selectedOwner)}
        onOpenChange={(o) => !o && setSelectedOwner(null)}
        title={selectedOwner ? `${selectedOwner.firstName} ${selectedOwner.lastName}` : ''}
        subtitle={
          selectedOwner ? `@${selectedOwner.username} · ${selectedOwner.email}` : undefined
        }
        badge={
          selectedOwner ? (
            <Badge variant="platform">Сервисов: {selectedOwnerServices.length}</Badge>
          ) : undefined
        }
        headerExtra={
          <SegmentedTabs
            layoutId="owner-drawer-tabs"
            value={drawerTab}
            onChange={setDrawerTab}
            options={[
              { value: 'profile', label: 'Профиль' },
              { value: 'services', label: 'Сервисы', badge: selectedOwnerServices.length },
              { value: 'json', label: 'JSON' },
            ]}
          />
        }
        footer={
          selectedOwner && (
            <div className="flex items-center justify-between gap-2">
              <Button
                type="button"
                variant="danger"
                size="sm"
                onClick={() => setConfirmDeleteOpen(true)}
              >
                <Trash2 className="h-3.5 w-3.5" />
                Удалить владельца
              </Button>
              <Button
                type="button"
                variant="ghost"
                size="sm"
                onClick={() => setSelectedOwner(null)}
              >
                Закрыть
              </Button>
            </div>
          )
        }
      >
        {selectedOwner && drawerTab === 'profile' && (
          <div className="space-y-5">
            <div className="grid grid-cols-2 gap-3 rounded-xl border border-border bg-subtle p-3.5 text-xs">
              <div className="col-span-2 flex items-center justify-between gap-2">
                <span className="font-mono text-[10px] uppercase text-muted">Owner UUID</span>
                <CopyChip value={selectedOwner.id} full />
              </div>
              <div>
                <div className="font-mono text-[10px] uppercase text-muted">Логин</div>
                <div className="mt-1 font-mono text-foreground">@{selectedOwner.username}</div>
              </div>
              <div>
                <div className="font-mono text-[10px] uppercase text-muted">Создан</div>
                <div className="mt-1 font-mono text-[11px] text-secondary tabular-nums">
                  {formatDateTime(selectedOwner.created)}
                </div>
              </div>
              <div className="col-span-2">
                <div className="font-mono text-[10px] uppercase text-muted">Email</div>
                <div className="mt-1 font-mono text-secondary">{selectedOwner.email}</div>
              </div>
            </div>

            <form onSubmit={handleUpdate} className="space-y-3 border-t border-border pt-4">
              <div className="font-mono text-[10px] uppercase tracking-wider text-muted">
                Редактирование профиля
              </div>
              <div className="grid grid-cols-2 gap-3">
                <div className="space-y-1.5">
                  <Label>Имя</Label>
                  <Input
                    required
                    value={editFirstName}
                    onChange={(e) => setEditFirstName(e.target.value)}
                  />
                </div>
                <div className="space-y-1.5">
                  <Label>Фамилия</Label>
                  <Input
                    required
                    value={editLastName}
                    onChange={(e) => setEditLastName(e.target.value)}
                  />
                </div>
              </div>
              <div className="flex justify-end">
                <Button type="submit" size="sm" disabled={updateMutation.isPending}>
                  {updateMutation.isPending ? 'Сохранение…' : 'Сохранить изменения'}
                </Button>
              </div>
            </form>
          </div>
        )}

        {selectedOwner && drawerTab === 'services' && (
          <div className="space-y-3">
            <div className="flex items-center justify-between">
              <span className="font-mono text-[10px] uppercase tracking-wider text-muted">
                Сервисы владельца ({selectedOwnerServices.length})
              </span>
              <Button
                size="sm"
                variant="secondary"
                onClick={() => {
                  const owner = selectedOwner
                  setSelectedOwner(null)
                  setCreateSvcOwner(owner)
                  setSvcName('')
                  setSvcDesc('')
                }}
              >
                <Plus className="h-3 w-3" />
                Добавить сервис
              </Button>
            </div>

            {selectedOwnerServices.length === 0 ? (
              <EmptyState
                icon={<Boxes className="h-4 w-4" />}
                title="У владельца пока нет сервисов"
                description="Создайте первый сервис прямо для этого аккаунта."
              />
            ) : (
              <div className="space-y-2">
                {selectedOwnerServices.map((svc) => (
                  <button
                    key={svc.id}
                    type="button"
                    onClick={() => {
                      setSelectedOwner(null)
                      openService(svc.id)
                    }}
                    className="flex w-full items-center justify-between gap-2 rounded-xl border border-border bg-subtle px-3.5 py-3 text-left text-xs transition-colors hover:border-border-strong hover:bg-elevated cursor-pointer"
                  >
                    <div className="min-w-0">
                      <div className="flex items-center gap-2 font-medium text-foreground">
                        <span className="truncate">{svc.name}</span>
                        {svc.id === activeServiceId && <Badge variant="ui">Активный</Badge>}
                      </div>
                      {svc.description && (
                        <p className="mt-0.5 truncate text-[11px] text-secondary">
                          {svc.description}
                        </p>
                      )}
                      <div className="mt-1 font-mono text-[10px] text-muted">{svc.id}</div>
                    </div>
                    <span className="shrink-0 font-mono text-[11px] text-muted">Открыть →</span>
                  </button>
                ))}
              </div>
            )}
          </div>
        )}

        {selectedOwner && drawerTab === 'json' && (
          <JsonViewer data={selectedOwner} title="OwnerDto" maxHeightClass="max-h-[70vh]" />
        )}
      </SlideOverDrawer>

      <ConfirmDialog
        open={confirmDeleteOpen}
        onOpenChange={setConfirmDeleteOpen}
        title="Удалить владельца?"
        description={
          selectedOwnerServices.length > 0
            ? `Внимание: удаление @${selectedOwner?.username ?? ''} каскадно удалит все принадлежащие ему сервисы (${selectedOwnerServices.length} шт.).`
            : `Учётная запись @${selectedOwner?.username ?? ''} будет удалена.`
        }
        confirmLabel="Удалить владельца"
        pending={deleteMutation.isPending}
        onConfirm={() => {
          if (selectedOwner) deleteMutation.mutate(selectedOwner.id)
        }}
      />

      <Modal
        open={createOpen}
        onOpenChange={setCreateOpen}
        title="Зарегистрировать владельца"
        description="Создание новой учётной записи владельца"
      >
        <form onSubmit={handleCreate} className="space-y-3.5">
          <div className="space-y-1.5">
            <Label>Логин (3–32 символа)</Label>
            <Input
              required
              pattern="[A-Za-z0-9_.\-]{3,32}"
              value={username}
              onChange={(e) => setUsername(e.target.value)}
              placeholder="ded_moroz"
            />
          </div>
          <div className="grid grid-cols-2 gap-3">
            <div className="space-y-1.5">
              <Label>Имя</Label>
              <Input required value={firstName} onChange={(e) => setFirstName(e.target.value)} />
            </div>
            <div className="space-y-1.5">
              <Label>Фамилия</Label>
              <Input required value={lastName} onChange={(e) => setLastName(e.target.value)} />
            </div>
          </div>
          <div className="space-y-1.5">
            <Label>Email</Label>
            <Input
              required
              type="email"
              value={email}
              onChange={(e) => setEmail(e.target.value)}
              placeholder="ivan@example.com"
            />
          </div>
          <div className="space-y-1.5">
            <Label>Пароль (минимум 8 символов)</Label>
            <Input
              required
              type="password"
              minLength={8}
              value={password}
              onChange={(e) => setPassword(e.target.value)}
            />
          </div>
          <div className="flex justify-end gap-2 pt-2">
            <Button type="button" variant="ghost" onClick={() => setCreateOpen(false)}>
              Отмена
            </Button>
            <Button type="submit" disabled={createMutation.isPending}>
              {createMutation.isPending ? 'Сохранение…' : 'Создать'}
            </Button>
          </div>
        </form>
      </Modal>

      <Modal
        open={Boolean(createSvcOwner)}
        onOpenChange={(o) => !o && setCreateSvcOwner(null)}
        title={createSvcOwner ? `Новый сервис · @${createSvcOwner.username}` : 'Новый сервис'}
        description="Привязка нового сервиса к выбранному владельцу"
      >
        <form onSubmit={handleCreateService} className="space-y-3.5">
          <div className="space-y-1.5">
            <Label>Название сервиса</Label>
            <Input
              required
              value={svcName}
              onChange={(e) => setSvcName(e.target.value)}
              placeholder="Дед Мороз"
            />
          </div>
          <div className="space-y-1.5">
            <Label>Описание</Label>
            <Textarea
              value={svcDesc}
              onChange={(e) => setSvcDesc(e.target.value)}
              placeholder="Краткое описание"
            />
          </div>
          <div className="flex justify-end gap-2 pt-2">
            <Button type="button" variant="ghost" onClick={() => setCreateSvcOwner(null)}>
              Отмена
            </Button>
            <Button type="submit" disabled={createServiceMutation.isPending}>
              Создать
            </Button>
          </div>
        </form>
      </Modal>
    </div>
  )
}
