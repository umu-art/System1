import { useInfiniteQuery, useQueryClient } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import type { ChannelDto } from 's1-ui-api'
import { channelsApi, nextPage } from '@/studio/api'
import { useLocale } from '@/studio/locale'
import { Actions, Feedback, LoadError, SecretField, useWrite, type PanelProps } from './controls'
import { SettingsRowsLoading } from './SettingsLoading'
import telegram from './telegram.svg'
import max from './max.svg'
import { Icon } from '../Icon'
import s from './Settings.module.css'

const providers = [
  { platform: 'telegram', label: 'Telegram', icon: telegram },
  { platform: 'max', label: 'MAX', icon: max },
] as const

type Provider = (typeof providers)[number]['platform']
type Editor = { type: 'create' } | { type: 'update' | 'delete'; id: string }

function username(bot: ChannelDto) {
  if (!bot.botUsername) return ''
  return bot.platform === 'telegram' && !bot.botUsername.startsWith('@')
    ? '@' + bot.botUsername
    : bot.botUsername
}

export function Channels({ serviceId, busy, setBusy }: PanelProps) {
  const { t } = useLocale()
  const client = useQueryClient()
  const [editor, setEditor] = useState<Editor | null>(null)
  const [platform, setPlatform] = useState<Provider>('telegram')
  const write = useWrite(setBusy)
  const queryKey = ['studio', 'channels', serviceId] as const
  const channels = useInfiniteQuery({
    queryKey,
    initialPageParam: 0,
    retry: false,
    queryFn: ({ pageParam, signal }) =>
      channelsApi.listChannels({ serviceId, page: pageParam, size: 100 }, { signal }),
    getNextPageParam: nextPage,
  })

  function edit(next: Editor | null) {
    write.clear()
    setEditor(next)
    if (next?.type === 'create') setPlatform('telegram')
  }

  function requestError(status?: number) {
    if (status === 409)
      return t(
        'Этот бот уже подключён. Проверьте список каналов.',
        'This bot is already connected. Check the channel list.',
      )
    if (status === 404)
      return t(
        'Сервис или канал недоступен. Обновите страницу.',
        'The service or channel is unavailable. Reload the page.',
      )
    if (editor?.type === 'delete')
      return t(
        'Не удалось удалить канал. Проверьте его состояние перед повтором.',
        'Could not delete the channel. Check its status before trying again.',
      )
    if (status === 400 || status === 422)
      return editor?.type === 'update'
        ? t(
            'Проверьте, что токен действителен и относится к этому боту.',
            'Check that the token is valid and belongs to this bot.',
          )
        : t(
            'Проверьте токен и выбранную платформу.',
            'Check the bot token and the selected platform.',
          )
    return t(
      'Не удалось подтвердить подключение. Проверьте список каналов перед повтором.',
      'Could not confirm the connection. Check the channel list before trying again.',
    )
  }

  function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (!editor || busy) return
    const token = String(new FormData(event.currentTarget).get('secret') ?? '').trim()
    if (editor.type !== 'delete' && !token) {
      write.setError(t('Вставьте токен бота.', 'Enter the bot token.'))
      return
    }
    const success = {
      create: t('Канал подключён', 'Channel connected'),
      update: t('Токен заменён', 'Token replaced'),
      delete: t('Канал удалён', 'Channel deleted'),
    }
    void write.submit(
      async () => {
        if (editor.type === 'create') {
          await channelsApi.createChannel({ createChannelRequest: { serviceId, platform, token } })
        } else if (editor.type === 'update') {
          await channelsApi.updateChannel({ updateChannelRequest: { id: editor.id, token } })
        } else {
          await channelsApi.deleteChannel({ id: editor.id })
          for (const resource of ['dialogs', 'messages']) {
            void client.invalidateQueries({ queryKey: ['studio', resource, serviceId] })
          }
        }
        setEditor(null)
        await client.invalidateQueries({ queryKey })
      },
      success[editor.type],
      requestError,
    )
  }

  function form(bot?: ChannelDto) {
    if (!editor) return null
    const remove = editor.type === 'delete'
    const action = remove
      ? t('Удалить канал', 'Delete channel')
      : bot
        ? t('Заменить токен', 'Replace token')
        : t('Подключить', 'Connect')
    return (
      <form
        key={editor.type}
        onSubmit={save}
        autoComplete="off"
        className={s.form}
        onInput={() => write.setError('')}
        onKeyDown={(event) => {
          if (event.key === 'Escape' && !busy) edit(null)
        }}
      >
        <fieldset disabled={busy}>
          {remove && bot ? (
            <>
              <h3>
                {t('Удалить канал', 'Delete channel')} «{username(bot) || bot.platform}»?
              </h3>
              <p className={s.warning}>
                {t(
                  'Бот перестанет получать и отправлять сообщения через этот сервис. Все диалоги канала и их история станут недоступны в System1.',
                  'This service will stop receiving and sending messages through the bot. All conversations on this channel and their history will become inaccessible in System1.',
                )}
              </p>
            </>
          ) : bot ? (
            <SecretField
              focus
              label={t('Новый токен бота', 'New bot token')}
              placeholder={t('Вставьте новый токен', 'Paste the new token')}
              hint={t(
                'Используйте токен этого же бота. Для другого бота добавьте канал.',
                'Use a token for the same bot. To connect another bot, add a channel.',
              )}
            />
          ) : (
            <>
              <h3>{t('Новый канал', 'New channel')}</h3>
              <div className={s.choices} role="radiogroup" aria-label={t('Платформа', 'Platform')}>
                {providers.map((provider) => (
                  <label key={provider.platform}>
                    <input
                      type="radio"
                      name="platform"
                      checked={provider.platform === platform}
                      onChange={() => setPlatform(provider.platform)}
                    />
                    <span>
                      <ChannelIcon src={provider.icon} />
                      {provider.label}
                      <Icon name="check" size={16} />
                    </span>
                  </label>
                ))}
              </div>
              <SecretField
                key={platform}
                label={t('Токен бота', 'Bot token')}
                placeholder={t('Вставьте токен', 'Paste the token')}
                hint={
                  platform === 'telegram'
                    ? t(
                        'Скопируйте токен у @BotFather в Telegram.',
                        'Copy your token from @BotFather in Telegram.',
                      )
                    : t(
                        'Скопируйте токен из настроек бота в MAX.',
                        'Copy the token from the bot settings in MAX.',
                      )
                }
              />
            </>
          )}
          {write.error && (
            <p className={s.error} role="alert">
              {write.error}
            </p>
          )}
          <Actions
            busy={busy}
            danger={remove}
            onCancel={() => edit(null)}
            extra={
              bot &&
              !remove && (
                <button
                  className={s.deleteLink}
                  type="button"
                  onClick={() => edit({ type: 'delete', id: bot.id })}
                >
                  {t('Удалить канал', 'Delete channel')}
                </button>
              )
            }
          >
            {action}
          </Actions>
        </fieldset>
      </form>
    )
  }

  const bots = channels.data?.pages.flatMap((page) => page.items) ?? []
  return (
    <>
      <div className={s.heading}>
        <h2 tabIndex={-1}>{t('Каналы', 'Channels')}</h2>
        {editor?.type !== 'create' && (
          <button
            className={s.primary}
            type="button"
            disabled={busy || channels.isPending}
            onClick={() => edit({ type: 'create' })}
          >
            <Icon name="plus" size={16} />
            {t('Добавить канал', 'Add channel')}
          </button>
        )}
      </div>
      <Feedback message={write.notice} />
      {editor?.type === 'create' && form()}
      {channels.isPending && <SettingsRowsLoading section="channels" />}
      {channels.isError && !channels.isFetchNextPageError && (
        <LoadError onRetry={() => void channels.refetch()}>
          {t('Не удалось загрузить каналы.', 'Could not load channels.')}
        </LoadError>
      )}
      {!bots.length && !editor && channels.isSuccess && (
        <p className={s.empty}>
          {t(
            'Подключите бота Telegram или MAX, чтобы получать сообщения клиентов.',
            'Connect a Telegram or MAX bot to receive customer messages.',
          )}
        </p>
      )}
      {bots.length > 0 && (
        <div className={s.list}>
          {bots.map((bot) => {
            const provider = providers.find((item) => item.platform === bot.platform)
            const open = editor && 'id' in editor && editor.id === bot.id
            return (
              <div key={bot.id}>
                <div className={s.row}>
                  {provider ? (
                    <ChannelIcon src={provider.icon} />
                  ) : (
                    <span className={s.icon}>
                      <Icon name="chat" size={19} />
                    </span>
                  )}
                  <div className={s.details}>
                    <h3>{provider?.label ?? bot.platform}</h3>
                    <p className={s.note}>{username(bot)}</p>
                  </div>
                  {bot.status === 'active' ? (
                    <span className={s.connected}>
                      <Icon name="check" size={14} />
                      {t('Подключён', 'Connected')}
                    </span>
                  ) : (
                    <span className={s.inactive}>{t('Отключён', 'Disabled')}</span>
                  )}
                  {provider && (
                    <button
                      type="button"
                      className={s.secondary}
                      aria-expanded={Boolean(open)}
                      disabled={busy}
                      onClick={() => edit(open ? null : { type: 'update', id: bot.id })}
                    >
                      {open ? t('Свернуть', 'Collapse') : t('Настроить', 'Manage')}
                    </button>
                  )}
                </div>
                {open && form(bot)}
              </div>
            )
          })}
        </div>
      )}
      {channels.isFetchNextPageError && (
        <p role="alert" className={s.error}>
          {t('Не удалось загрузить остальные каналы.', 'Could not load more channels.')}
        </p>
      )}
      {channels.hasNextPage && (
        <button
          type="button"
          disabled={busy || channels.isFetching}
          aria-busy={channels.isFetchingNextPage}
          className={s.more}
          onClick={() => void channels.fetchNextPage()}
        >
          <span>{t('Показать ещё', 'Show more')}</span>
          {channels.isFetchingNextPage && <span aria-hidden="true" className={s.spinner} />}
        </button>
      )}
    </>
  )
}

function ChannelIcon({ src }: { src: string }) {
  return (
    <span className={s.channelIcon}>
      <img src={src} alt="" width={35} height={35} />
    </span>
  )
}
