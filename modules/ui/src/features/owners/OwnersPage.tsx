import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Boxes, Check, Copy, Plus, Trash2 } from 'lucide-react'
import { useState, type FormEvent } from 'react'
import type { OwnerDto, ServiceDto } from 's1-ui-api'
import { Badge, Button, Card, Input, JsonViewer, Label, Modal, Textarea } from '@/components/ui'
import { ownersApi, servicesApi } from '@/lib/api'
import { useAppState } from '@/lib/app-state'
import { formatDateTime, shortUuid } from '@/lib/utils'
import { toast } from 'sonner'

export function OwnersPage() {
  const queryClient = useQueryClient()
  const { activeServiceId, openService } = useAppState()

  const [createOpen, setCreateOpen] = useState(false)
  const [selectedOwner, setSelectedOwner] = useState<OwnerDto | null>(null)
  const [createSvcOwner, setCreateSvcOwner] = useState<OwnerDto | null>(null)
  const [copiedId, setCopiedId] = useState<string | null>(null)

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
    queryKey: ['owners'],
    queryFn: () => ownersApi.listOwners({ page: 0, size: 100 }),
  })

  const servicesQuery = useQuery({
    queryKey: ['services'],
    queryFn: () => servicesApi.listServices({ page: 0, size: 100 }),
  })

  const owners = ownersQuery.data?.items ?? []
  const allServices = servicesQuery.data?.items ?? []

  const servicesByOwner = new Map<string, ServiceDto[]>()
  for (const svc of allServices) {
    const list = servicesByOwner.get(svc.ownerId) ?? []
    list.push(svc)
    servicesByOwner.set(svc.ownerId, list)
  }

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
      window.location.reload()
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
    setEditFirstName(owner.firstName)
    setEditLastName(owner.lastName)
  }

  const handleCopy = async (id: string) => {
    await navigator.clipboard.writeText(id)
    setCopiedId(id)
    setTimeout(() => setCopiedId(null), 1400)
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
      <div className="flex items-center justify-between gap-3">
        <p className="text-xs text-muted">
          Владельцев: <span className="font-mono text-foreground">{ownersQuery.data?.total ?? 0}</span>
          {' · '}
          Сервисов: <span className="font-mono text-foreground">{allServices.length}</span>
        </p>
        <Button size="sm" onClick={() => setCreateOpen(true)}>
          <Plus className="h-3.5 w-3.5" />
          Новый владелец
        </Button>
      </div>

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
              {!ownersQuery.isLoading && owners.length === 0 && (
                <tr>
                  <td colSpan={4} className="px-4 py-8 text-center text-muted">
                    Владельцев нет
                  </td>
                </tr>
              )}
              {owners.map((owner) => {
                const ownerServices = servicesByOwner.get(owner.id) ?? []
                return (
                  <tr
                    key={owner.id}
                    onClick={() => openOwnerDetails(owner)}
                    className="transition-colors hover:bg-subtle/60 cursor-pointer"
                  >
                    <td className="px-4 py-3">
                      <div className="font-medium text-foreground">
                        {owner.firstName} {owner.lastName}
                      </div>
                      <div className="mt-0.5 font-mono text-[11px] text-muted">
                        @{owner.username} · {owner.email}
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
                        {ownerServices.length === 0 && (
                          <span className="text-[11px] text-muted">—</span>
                        )}
                      </div>
                    </td>
                    <td className="px-4 py-3 font-mono text-[11px] text-muted">
                      <button
                        type="button"
                        onClick={(e) => {
                          e.stopPropagation()
                          void handleCopy(owner.id)
                        }}
                        className="inline-flex items-center gap-1 hover:text-foreground cursor-pointer"
                      >
                        {copiedId === owner.id ? (
                          <Check className="h-3 w-3 text-domain-analytics" />
                        ) : (
                          <Copy className="h-3 w-3" />
                        )}
                        {shortUuid(owner.id)}
                      </button>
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

      {/* Owner Details, Services, Edit & Delete Modal */}
      <Modal
        open={Boolean(selectedOwner)}
        onOpenChange={(o) => !o && setSelectedOwner(null)}
        title={selectedOwner ? `${selectedOwner.firstName} ${selectedOwner.lastName}` : ''}
        description={
          selectedOwner ? `@${selectedOwner.username} · ${selectedOwner.email}` : undefined
        }
        className="max-w-xl max-h-[85vh] overflow-y-auto"
      >
        {selectedOwner && (
          <div className="space-y-5">
            <div className="space-y-2">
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
                <p className="rounded-lg border border-border bg-subtle p-3 text-xs text-muted">
                  У владельца пока нет сервисов
                </p>
              ) : (
                <div className="space-y-1.5">
                  {selectedOwnerServices.map((svc) => (
                    <button
                      key={svc.id}
                      type="button"
                      onClick={() => {
                        setSelectedOwner(null)
                        openService(svc.id)
                      }}
                      className="flex w-full items-center justify-between gap-2 rounded-lg border border-border bg-subtle px-3 py-2.5 text-left text-xs transition-colors hover:border-border-strong hover:bg-elevated cursor-pointer"
                    >
                      <div className="min-w-0">
                        <div className="flex items-center gap-2 font-medium text-foreground">
                          <span className="truncate">{svc.name}</span>
                          {svc.id === activeServiceId && <Badge variant="inverted">Активный</Badge>}
                        </div>
                        <div className="mt-0.5 font-mono text-[10px] text-muted">{svc.id}</div>
                      </div>
                      <span className="shrink-0 text-[11px] text-muted">Открыть →</span>
                    </button>
                  ))}
                </div>
              )}
            </div>

            <form onSubmit={handleUpdate} className="space-y-3 border-t border-border pt-4">
              <div className="font-mono text-[10px] uppercase tracking-wider text-muted">
                Настройки владельца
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

            <JsonViewer data={selectedOwner} title="OwnerDto" />

            <div className="flex justify-between border-t border-border pt-3">
              <Button
                type="button"
                variant="danger"
                size="sm"
                disabled={deleteMutation.isPending}
                onClick={() => deleteMutation.mutate(selectedOwner.id)}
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
          </div>
        )}
      </Modal>

      {/* Create Owner Modal */}
      <Modal
        open={createOpen}
        onOpenChange={setCreateOpen}
        title="Зарегистрировать владельца"
        description="POST /api/owners/owner"
      >
        <form onSubmit={handleCreate} className="space-y-3.5">
          <div className="space-y-1.5">
            <Label>Логин (3–32 символа)</Label>
            <Input
              required
              pattern="^[A-Za-z0-9_.-]{3,32}$"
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

      {/* Create Service for specific Owner Modal */}
      <Modal
        open={Boolean(createSvcOwner)}
        onOpenChange={(o) => !o && setCreateSvcOwner(null)}
        title={createSvcOwner ? `Новый сервис · @${createSvcOwner.username}` : 'Новый сервис'}
        description="POST /api/owners/service"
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
