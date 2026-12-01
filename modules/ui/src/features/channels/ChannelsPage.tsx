import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ExternalLink, KeyRound, Plus, Radio, Trash2 } from 'lucide-react'
import { useState, type FormEvent } from 'react'
import type { ChannelDto, ChannelPlatform } from 's1-ui-api'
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
} from '@/components/ui'
import { channelsApi } from '@/lib/api'
import { useAppState } from '@/lib/app-state'
import { queryKeys } from '@/lib/query-keys'
import { cn, formatDateTime, shortUuid } from '@/lib/utils'
import { toast } from 'sonner'

const PLATFORMS: ChannelPlatform[] = ['telegram', 'vk', 'whatsapp', 'max']

const PLATFORM_META: Record<
  ChannelPlatform,
  {
    label: string
    short: string
    hint: string
    placeholder: string
    badgeVariant: 'ui' | 'platform' | 'analytics' | 'copilot'
  }
> = {
  telegram: {
    label: 'Telegram',
    short: 'TG',
    hint: 'Токен из @BotFather — имя бота подтянется автоматически',
    placeholder: '123456789:AAF...',
    badgeVariant: 'ui',
  },
  vk: {
    label: 'ВКонтакте',
    short: 'VK',
    hint: 'Ключ доступа сообщества ВКонтакте с правами на сообщения',
    placeholder: 'vk1.a....',
    badgeVariant: 'platform',
  },
  whatsapp: {
    label: 'WhatsApp',
    short: 'WA',
    hint: 'Токен Cloud API / провайдера WhatsApp Business',
    placeholder: 'EAAG...',
    badgeVariant: 'analytics',
  },
  max: {
    label: 'MAX',
    short: 'MAX',
    hint: 'Бот-токен платформы MAX',
    placeholder: 'max_token_...',
    badgeVariant: 'copilot',
  },
}

type ChannelDrawerTab = 'connection' | 'json'

export function ChannelsPage() {
  const queryClient = useQueryClient()
  const { activeServiceId, activeService } = useAppState()

  const [createOpen, setCreateOpen] = useState(false)
  const [selectedChannel, setSelectedChannel] = useState<ChannelDto | null>(null)
  const [drawerTab, setDrawerTab] = useState<ChannelDrawerTab>('connection')
  const [confirmDeleteOpen, setConfirmDeleteOpen] = useState(false)

  const [platform, setPlatform] = useState<ChannelPlatform>('telegram')
  const [token, setToken] = useState('')
  const [newToken, setNewToken] = useState('')

  const channelsQuery = useQuery({
    queryKey: queryKeys.channels(activeServiceId),
    enabled: Boolean(activeServiceId),
    queryFn: () => channelsApi.listChannels({ serviceId: activeServiceId, page: 0, size: 100 }),
  })

  const channelDetailQuery = useQuery({
    queryKey: queryKeys.channel(selectedChannel?.id ?? ''),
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
      toast.success('Канал отключён')
      setConfirmDeleteOpen(false)
      setSelectedChannel(null)
      void queryClient.invalidateQueries({ queryKey: ['channels', activeServiceId] })
    },
  })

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

  const openChannelDrawer = (ch: ChannelDto) => {
    setSelectedChannel(ch)
    setDrawerTab('connection')
    setNewToken('')
  }

  return (
    <div className="@container mx-auto max-w-6xl space-y-5 p-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex items-center gap-2.5 text-xs text-muted">
          <span>
            Каналы сервиса{' '}
            <span className="font-medium text-foreground">{activeService?.name ?? '—'}</span>
          </span>
          <span className="font-mono text-foreground tabular-nums">
            ({channelsQuery.data?.total ?? 0})
          </span>
        </div>
        <Button size="sm" disabled={!activeServiceId} onClick={() => setCreateOpen(true)}>
          <Plus className="h-3.5 w-3.5" />
          Подключить бота
        </Button>
      </div>

      {!activeServiceId ? (
        <EmptyState
          icon={<Radio className="h-5 w-5" />}
          title="Не выбран активный сервис"
          description="Выберите сервис в левом переключателе контекста, чтобы управлять его ботами."
        />
      ) : channelsQuery.isLoading ? (
        <div className="grid grid-cols-1 gap-4 @2xl:grid-cols-2 @5xl:grid-cols-3">
          {[0, 1].map((i) => (
            <Card key={i} className="h-40 animate-pulse bg-surface/60 p-5" />
          ))}
        </div>
      ) : channels.length === 0 ? (
        <EmptyState
          icon={<Radio className="h-5 w-5" />}
          title="К сервису не подключён ни один бот"
          description="Подключите Telegram, ВКонтакте, WhatsApp или MAX — шлюз начнёт принимать и отправлять сообщения."
          action={
            <Button size="sm" onClick={() => setCreateOpen(true)}>
              <Plus className="h-3.5 w-3.5" />
              Подключить первого бота
            </Button>
          }
        />
      ) : (
        <div className="grid grid-cols-1 gap-4 @2xl:grid-cols-2 @5xl:grid-cols-3">
          {channels.map((ch) => {
            const meta = PLATFORM_META[ch.platform]
            const active = ch.status === 'active'
            const tgUrl =
              ch.platform === 'telegram' && ch.botUsername
                ? `https://t.me/${ch.botUsername.replace(/^@/, '')}`
                : null

            return (
              <Card
                key={ch.id}
                interactive
                onClick={() => openChannelDrawer(ch)}
                className="flex flex-col justify-between p-4.5"
              >
                <div>
                  <div className="flex items-start justify-between gap-2">
                    <div className="flex items-center gap-2.5 min-w-0">
                      <div className="flex h-9 w-9 shrink-0 items-center justify-center rounded-lg border border-border-strong bg-elevated font-mono text-[11px] font-semibold text-foreground">
                        {meta.short}
                      </div>
                      <div className="min-w-0">
                        <div className="flex items-center gap-2">
                          <StatusDot tone={active ? 'analytics' : 'muted'} pulse={active} />
                          <span className="truncate text-sm font-semibold text-foreground">
                            {ch.botUsername ? `@${ch.botUsername}` : meta.label}
                          </span>
                        </div>
                        <div className="mt-0.5 truncate whitespace-nowrap font-mono text-[11px] text-muted">
                          {meta.label} · {active ? 'Активен' : 'Отключён'}
                        </div>
                      </div>
                    </div>

                    <Badge variant={meta.badgeVariant} className="shrink-0">
                      {ch.platform.toUpperCase()}
                    </Badge>
                  </div>

                  {tgUrl && (
                    <div className="mt-3.5">
                      <a
                        href={tgUrl}
                        target="_blank"
                        rel="noreferrer"
                        onClick={(e) => e.stopPropagation()}
                        className="inline-flex items-center gap-1.5 rounded-md border border-border bg-subtle px-2.5 py-1 font-mono text-[11px] text-secondary transition-colors hover:border-border-strong hover:text-foreground"
                      >
                        <ExternalLink className="h-3 w-3" />
                        t.me/{ch.botUsername.replace(/^@/, '')}
                      </a>
                    </div>
                  )}
                </div>

                <div className="mt-4 flex items-center justify-between gap-2 border-t border-border pt-3">
                  <CopyChip value={ch.id} />
                  <span className="font-mono text-[11px] text-muted tabular-nums">
                    {formatDateTime(ch.created)}
                  </span>
                </div>
              </Card>
            )
          })}
        </div>
      )}

      <SlideOverDrawer
        open={Boolean(selectedChannel)}
        onOpenChange={(o) => !o && setSelectedChannel(null)}
        title={detail?.botUsername ? `@${detail.botUsername}` : detail?.platform || 'Канал'}
        subtitle={
          detail ? `${PLATFORM_META[detail.platform].label} · ${shortUuid(detail.id)}` : undefined
        }
        badge={
          detail && (
            <Badge variant={detail.status === 'active' ? 'analytics' : 'default'}>
              <StatusDot
                tone={detail.status === 'active' ? 'analytics' : 'muted'}
                className="h-1.5 w-1.5"
              />
              {detail.status === 'active' ? 'Активен' : 'Отключён'}
            </Badge>
          )
        }
        headerExtra={
          <SegmentedTabs
            layoutId="channel-drawer-tabs"
            value={drawerTab}
            onChange={setDrawerTab}
            options={[
              { value: 'connection', label: 'Подключение' },
              { value: 'json', label: 'JSON' },
            ]}
          />
        }
        footer={
          detail && (
            <div className="flex items-center justify-between gap-2">
              <Button
                type="button"
                variant="danger"
                size="sm"
                onClick={() => setConfirmDeleteOpen(true)}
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
          )
        }
      >
        {detail && drawerTab === 'connection' && (
          <div className="space-y-5">
            <div className="grid grid-cols-2 gap-3 rounded-xl border border-border bg-subtle p-3.5 text-xs">
              <div>
                <div className="font-mono text-[10px] uppercase text-muted">Платформа</div>
                <div className="mt-1 font-medium text-foreground">
                  {PLATFORM_META[detail.platform].label}
                </div>
              </div>
              <div>
                <div className="font-mono text-[10px] uppercase text-muted">Подключён</div>
                <div className="mt-1 font-mono text-[11px] text-secondary tabular-nums">
                  {formatDateTime(detail.created)}
                </div>
              </div>
              <div className="col-span-2 flex items-center justify-between gap-2 border-t border-border pt-2.5">
                <span className="font-mono text-[10px] uppercase text-muted">Channel UUID</span>
                <CopyChip value={detail.id} full />
              </div>
              <div className="col-span-2 flex items-center justify-between gap-2">
                <span className="font-mono text-[10px] uppercase text-muted">Service UUID</span>
                <CopyChip value={detail.serviceId} full />
              </div>
            </div>

            {detail.platform === 'telegram' && detail.botUsername && (
              <div className="flex items-center justify-between rounded-xl border border-border bg-subtle px-3.5 py-2.5 text-xs">
                <span className="text-secondary">Открыть бота в Telegram</span>
                <a
                  href={`https://t.me/${detail.botUsername.replace(/^@/, '')}`}
                  target="_blank"
                  rel="noreferrer"
                  className="inline-flex items-center gap-1.5 font-mono text-xs font-medium text-foreground hover:underline"
                >
                  @{detail.botUsername.replace(/^@/, '')}
                  <ExternalLink className="h-3.5 w-3.5" />
                </a>
              </div>
            )}

            <form onSubmit={handleUpdateToken} className="space-y-3 border-t border-border pt-4">
              <div className="flex items-center gap-2 font-mono text-[10px] uppercase tracking-wider text-muted">
                <KeyRound className="h-3.5 w-3.5" />
                Ротация токена бота
              </div>
              <div className="flex gap-2">
                <Input
                  required
                  type="password"
                  value={newToken}
                  onChange={(e) => setNewToken(e.target.value)}
                  placeholder="Вставьте новый токен…"
                />
                <Button type="submit" disabled={!newToken.trim() || updateMutation.isPending}>
                  {updateMutation.isPending ? 'Сохранение…' : 'Обновить'}
                </Button>
              </div>
              <p className="text-[11px] text-muted">
                Бот должен остаться тем же самым. Токен в открытом виде на платформу не возвращается.
              </p>
            </form>
          </div>
        )}

        {detail && drawerTab === 'json' && (
          <JsonViewer data={detail} title="ChannelDto" maxHeightClass="max-h-[70vh]" />
        )}
      </SlideOverDrawer>

      <ConfirmDialog
        open={confirmDeleteOpen}
        onOpenChange={setConfirmDeleteOpen}
        title="Отключить канал?"
        description={`Бот ${detail?.botUsername ? `@${detail.botUsername}` : ''} перестанет получать входящие сообщения и отправлять ответы.`}
        confirmLabel="Отключить"
        pending={deleteMutation.isPending}
        onConfirm={() => {
          if (detail) deleteMutation.mutate(detail.id)
        }}
      />

      <Modal
        open={createOpen}
        onOpenChange={setCreateOpen}
        title="Подключить бота к сервису"
        description={`Контекст: ${activeService?.name ?? '—'}`}
      >
        <form onSubmit={handleCreate} className="space-y-4">
          <div className="space-y-2">
            <Label>Платформа</Label>
            <div className="grid grid-cols-2 gap-2">
              {PLATFORMS.map((p) => {
                const meta = PLATFORM_META[p]
                const selected = platform === p
                return (
                  <button
                    key={p}
                    type="button"
                    onClick={() => setPlatform(p)}
                    className={cn(
                      'flex items-center gap-2.5 rounded-xl border px-3 py-2.5 text-left text-xs transition-all cursor-pointer',
                      selected
                        ? 'border-foreground/50 bg-elevated font-semibold text-foreground'
                        : 'border-border bg-subtle text-secondary hover:border-border-strong hover:text-foreground',
                    )}
                  >
                    <span className="flex h-6 w-8 items-center justify-center rounded border border-border-strong bg-surface font-mono text-[10px]">
                      {meta.short}
                    </span>
                    <span>{meta.label}</span>
                  </button>
                )
              })}
            </div>
          </div>

          <div className="space-y-1.5">
            <Label>Токен бота</Label>
            <Input
              required
              type="password"
              value={token}
              onChange={(e) => setToken(e.target.value)}
              placeholder={PLATFORM_META[platform].placeholder}
            />
            <p className="text-[11px] text-muted">{PLATFORM_META[platform].hint}</p>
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
