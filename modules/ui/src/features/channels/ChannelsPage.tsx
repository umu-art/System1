import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Check, Copy, Plus, Trash2 } from 'lucide-react'
import { useState, type FormEvent } from 'react'
import type { ChannelDto, ChannelPlatform } from 's1-ui-api'
import { Badge, Button, Card, Input, JsonViewer, Label, Modal, StatusDot } from '@/components/ui'
import { channelsApi } from '@/lib/api'
import { useAppState } from '@/lib/app-state'
import { formatDateTime, shortUuid } from '@/lib/utils'
import { toast } from 'sonner'

const PLATFORMS: ChannelPlatform[] = ['telegram', 'vk', 'whatsapp', 'max']

export function ChannelsPage() {
  const queryClient = useQueryClient()
  const { activeServiceId, activeService } = useAppState()

  const [createOpen, setCreateOpen] = useState(false)
  const [selectedChannel, setSelectedChannel] = useState<ChannelDto | null>(null)
  const [platform, setPlatform] = useState<ChannelPlatform>('telegram')
  const [token, setToken] = useState('')
  const [newToken, setNewToken] = useState('')
  const [copiedId, setCopiedId] = useState<string | null>(null)

  const channelsQuery = useQuery({
    queryKey: ['channels', activeServiceId],
    enabled: Boolean(activeServiceId),
    queryFn: () => channelsApi.listChannels({ serviceId: activeServiceId, page: 0, size: 100 }),
  })

  const channelDetailQuery = useQuery({
    queryKey: ['channel', selectedChannel?.id],
    enabled: Boolean(selectedChannel?.id),
    queryFn: () => channelsApi.getChannel({ id: selectedChannel!.id }),
  })

  const channels = channelsQuery.data?.items ?? []
  const detail = channelDetailQuery.data ?? selectedChannel

  const createMutation = useMutation({
    mutationFn: () =>
      channelsApi.createChannel({
        createChannelRequest: {
          serviceId: activeServiceId,
          platform,
          token: token.trim(),
        },
      }),
    onSuccess: (created) => {
      toast.success(
        `Канал ${created.botUsername ? `@${created.botUsername}` : created.platform} подключён`,
      )
      setCreateOpen(false)
      setToken('')
      void queryClient.invalidateQueries({ queryKey: ['channels', activeServiceId] })
    },
  })

  const updateMutation = useMutation({
    mutationFn: () =>
      channelsApi.updateChannel({
        updateChannelRequest: {
          id: detail!.id,
          token: newToken.trim(),
        },
      }),
    onSuccess: (updated) => {
      toast.success('Токен бота обновлён')
      setNewToken('')
      setSelectedChannel(updated)
      void queryClient.invalidateQueries({ queryKey: ['channels', activeServiceId] })
      void queryClient.invalidateQueries({ queryKey: ['channel', updated.id] })
    },
  })

  const deleteMutation = useMutation({
    mutationFn: (id: string) => channelsApi.deleteChannel({ id }),
    onSuccess: () => {
      window.location.reload()
    },
  })

  const handleCopy = async (id: string) => {
    await navigator.clipboard.writeText(id)
    setCopiedId(id)
    setTimeout(() => setCopiedId(null), 1400)
  }

  const handleCreate = (e: FormEvent) => {
    e.preventDefault()
    if (!activeServiceId || !token.trim()) return
    createMutation.mutate()
  }

  const handleUpdateToken = (e: FormEvent) => {
    e.preventDefault()
    if (!detail || !newToken.trim()) return
    updateMutation.mutate()
  }

  return (
    <div className="mx-auto max-w-6xl space-y-5 p-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <p className="text-xs text-muted">
          Каналы сервиса{' '}
          <span className="font-medium text-foreground">{activeService?.name ?? '—'}</span>:{' '}
          <span className="font-mono text-foreground">{channelsQuery.data?.total ?? 0}</span>
        </p>
        <Button size="sm" disabled={!activeServiceId} onClick={() => setCreateOpen(true)}>
          <Plus className="h-3.5 w-3.5" />
          Подключить бота
        </Button>
      </div>

      {!activeServiceId ? (
        <Card className="p-10 text-center text-xs text-muted">
          Выберите активный сервис в сайдбаре.
        </Card>
      ) : (
        <Card className="overflow-hidden">
          <div className="overflow-x-auto">
            <table className="w-full text-left text-xs">
              <thead className="border-b border-border bg-subtle font-mono text-[10px] uppercase tracking-wider text-muted">
                <tr>
                  <th className="px-4 py-3 font-medium">Бот / Канал</th>
                  <th className="px-4 py-3 font-medium">Платформа</th>
                  <th className="px-4 py-3 font-medium">Статус</th>
                  <th className="px-4 py-3 font-medium">UUID</th>
                  <th className="px-4 py-3 font-medium">Подключён</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-border">
                {channelsQuery.isLoading && (
                  <tr>
                    <td colSpan={5} className="px-4 py-8 text-center text-muted">
                      Загрузка каналов…
                    </td>
                  </tr>
                )}
                {!channelsQuery.isLoading && channels.length === 0 && (
                  <tr>
                    <td colSpan={5} className="px-4 py-8 text-center text-muted">
                      К этому сервису не подключено ни одного канала
                    </td>
                  </tr>
                )}
                {channels.map((ch) => (
                  <tr
                    key={ch.id}
                    onClick={() => {
                      setSelectedChannel(ch)
                      setNewToken('')
                    }}
                    className="transition-colors hover:bg-subtle/60 cursor-pointer"
                  >
                    <td className="px-4 py-3 font-medium text-foreground">
                      <div className="flex items-center gap-2">
                        <StatusDot
                          tone={ch.status === 'active' ? 'analytics' : 'muted'}
                          pulse={ch.status === 'active'}
                        />
                        <span>{ch.botUsername ? `@${ch.botUsername}` : ch.platform}</span>
                      </div>
                    </td>
                    <td className="px-4 py-3">
                      <Badge variant="platform">{ch.platform.toUpperCase()}</Badge>
                    </td>
                    <td className="px-4 py-3 font-mono text-[11px] text-secondary">{ch.status}</td>
                    <td className="px-4 py-3 font-mono text-[11px] text-muted">
                      <button
                        type="button"
                        onClick={(e) => {
                          e.stopPropagation()
                          void handleCopy(ch.id)
                        }}
                        className="inline-flex items-center gap-1 hover:text-foreground cursor-pointer"
                      >
                        {copiedId === ch.id ? (
                          <Check className="h-3 w-3 text-domain-analytics" />
                        ) : (
                          <Copy className="h-3 w-3" />
                        )}
                        {shortUuid(ch.id)}
                      </button>
                    </td>
                    <td className="px-4 py-3 font-mono text-[11px] text-muted tabular-nums whitespace-nowrap">
                      {formatDateTime(ch.created)}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </Card>
      )}

      {/* Channel Detail & Edit Token Modal */}
      <Modal
        open={Boolean(selectedChannel)}
        onOpenChange={(o) => !o && setSelectedChannel(null)}
        title={detail?.botUsername ? `@${detail.botUsername}` : detail?.platform || 'Канал'}
        description="GET / PUT / DELETE /api/channels-gateway/channel"
        className="max-w-xl max-h-[85vh] overflow-y-auto"
      >
        {detail && (
          <div className="space-y-5">
            <div className="grid grid-cols-2 gap-3 rounded-xl border border-border bg-subtle p-3.5 text-xs">
              <div>
                <div className="font-mono text-[10px] uppercase text-muted">Платформа</div>
                <div className="mt-0.5 font-medium text-foreground">{detail.platform}</div>
              </div>
              <div>
                <div className="font-mono text-[10px] uppercase text-muted">Статус</div>
                <div className="mt-0.5 flex items-center gap-1.5 font-medium text-foreground">
                  <StatusDot tone={detail.status === 'active' ? 'analytics' : 'muted'} />
                  {detail.status}
                </div>
              </div>
              <div className="col-span-2">
                <div className="font-mono text-[10px] uppercase text-muted">Channel UUID</div>
                <div className="mt-0.5 font-mono text-[11px] text-secondary">{detail.id}</div>
              </div>
              <div className="col-span-2">
                <div className="font-mono text-[10px] uppercase text-muted">Service UUID</div>
                <div className="mt-0.5 font-mono text-[11px] text-secondary">
                  {detail.serviceId}
                </div>
              </div>
            </div>

            <form onSubmit={handleUpdateToken} className="space-y-3">
              <div className="space-y-1.5">
                <Label>Заменить токен бота</Label>
                <div className="flex gap-2">
                  <Input
                    required
                    type="password"
                    value={newToken}
                    onChange={(e) => setNewToken(e.target.value)}
                    placeholder="Вставьте новый токен из BotFather…"
                  />
                  <Button type="submit" disabled={!newToken.trim() || updateMutation.isPending}>
                    {updateMutation.isPending ? 'Сохранение…' : 'Сохранить'}
                  </Button>
                </div>
                <p className="text-[11px] text-muted">
                  Имя бота (@botUsername) подтягивается автоматически из платформы по токену.
                </p>
              </div>
            </form>

            <JsonViewer data={detail} title="ChannelDto" />

            <div className="flex justify-between border-t border-border pt-3">
              <Button
                type="button"
                variant="danger"
                size="sm"
                disabled={deleteMutation.isPending}
                onClick={() => deleteMutation.mutate(detail.id)}
              >
                <Trash2 className="h-3.5 w-3.5" />
                Отключить канал
              </Button>
              <Button
                type="button"
                variant="ghost"
                size="sm"
                onClick={() => setSelectedChannel(null)}
              >
                Закрыть
              </Button>
            </div>
          </div>
        )}
      </Modal>

      {/* Connect New Bot Modal */}
      <Modal
        open={createOpen}
        onOpenChange={setCreateOpen}
        title="Подключить бота к сервису"
        description="POST /api/channels-gateway/channel"
      >
        <form onSubmit={handleCreate} className="space-y-4">
          <div className="space-y-1.5">
            <Label>Платформа</Label>
            <select
              value={platform}
              onChange={(e) => setPlatform(e.target.value as ChannelPlatform)}
              className="flex h-9 w-full rounded-lg border border-border-strong bg-background px-3 text-sm text-foreground focus:outline-none"
            >
              {PLATFORMS.map((p) => (
                <option key={p} value={p}>
                  {p.toUpperCase()}
                </option>
              ))}
            </select>
          </div>
          <div className="space-y-1.5">
            <Label>Токен бота</Label>
            <Input
              required
              type="password"
              value={token}
              onChange={(e) => setToken(e.target.value)}
              placeholder="123456:ABC-DEF..."
            />
          </div>
          <div className="flex justify-end gap-2 pt-2">
            <Button type="button" variant="ghost" onClick={() => setCreateOpen(false)}>
              Отмена
            </Button>
            <Button type="submit" disabled={createMutation.isPending}>
              {createMutation.isPending ? 'Подключение…' : 'Подключить'}
            </Button>
          </div>
        </form>
      </Modal>
    </div>
  )
}
