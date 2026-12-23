import { Popover } from 'radix-ui'
import { useEffect, useLayoutEffect, useRef, useState } from 'react'
import type { DialogDto, ServiceClientDto } from 's1-ui-api'
import { navigate } from '@/lib/router'
import { StudioLink } from '../StudioLink'
import { studioPath, type DialogRoute } from '../routes'
import { ClientActions } from '../ClientActions'
import { Avatar } from '../Avatar'
import { Icon } from '../Icon'
import { useLocale } from '../locale'
import { MessageTimeline } from '../messages/MessageTimeline'
import { replyRestriction, selectedDialog } from './model'
import { draftKey } from './compose'
import { Skeleton } from '../Skeleton'
import {
  ComposerLoading,
  ConversationLoading,
  DetailLoading,
  PreviewLoading,
  QueueLoading,
  SubjectLoading,
  TimelineLoading,
} from './DialogsLoading'
import { Composer } from './Composer'
import { useHistory, useInbox } from './data'
import { useDrafts } from './drafts'
import { PaymentCheck } from '../scenarios/PaymentCheck'
import { Payments } from './Payments'
import s from './Dialogs.module.css'

interface Props {
  ownerId: string
  serviceId: string
  route: DialogRoute
  onMenu: () => void
}

export function Dialogs(props: Props) {
  return <Inbox key={props.route.clientId ?? '*'} {...props} />
}

function useSearchShortcut() {
  const searchInput = useRef<HTMLInputElement>(null)
  useEffect(() => {
    function focusSearch(event: KeyboardEvent) {
      if (
        event.key !== '/' ||
        event.defaultPrevented ||
        event.altKey ||
        event.ctrlKey ||
        event.metaKey ||
        event.isComposing
      )
        return
      if (
        event.target instanceof HTMLElement &&
        (event.target.isContentEditable ||
          event.target.closest('input,textarea,select,[role="dialog"],[role="alertdialog"]'))
      )
        return
      const input = searchInput.current
      if (!input?.getClientRects().length) return
      event.preventDefault()
      input.focus()
    }
    document.addEventListener('keydown', focusSearch)
    return () => document.removeEventListener('keydown', focusSearch)
  }, [])
  return searchInput
}

function useInboxWidth() {
  const inbox = useRef<HTMLDivElement>(null)
  const [wide, setWide] = useState(false)
  const [split, setSplit] = useState(false)
  useLayoutEffect(() => {
    const container = inbox.current
    if (!container) return
    const resize = () => {
      setWide(window.innerWidth > 1149 && container.clientWidth > 990)
      setSplit(container.clientWidth > 608)
    }
    const observer = new ResizeObserver(resize)
    observer.observe(container)
    resize()
    return () => observer.disconnect()
  }, [])
  return { inbox, wide, split }
}

function Inbox({ serviceId, ownerId, route, onMenu }: Props) {
  const { t, locale } = useLocale()
  const { drafts } = useDrafts()
  const { clientId, dialogId: selectedId, blocked } = route
  const status = blocked ? 'client_blocked_bot' : undefined
  const [search, setSearch] = useState('')
  const searchInput = useSearchShortcut()
  const { inbox, wide, split } = useInboxWidth()
  const [cardPreference, setCardPreference] = useState<boolean>()
  const {
    dialogs,
    rows,
    people,
    latest,
    accountErrors,
    lookup,
    loadingClients,
    pendingAccounts,
    loadingPreviews,
  } = useInbox(serviceId, clientId, status, selectedId)
  const total = dialogs.data?.pages[0]?.total ?? 0
  const limited = total > rows.length
  const labels = {
    title: t('Диалоги', 'Dialogs'),
    group: t('Групповой диалог', 'Group conversation'),
    unnamed: t('Без имени', 'Unnamed customer'),
    blocked: t('Клиент заблокировал бота', 'Customer blocked the bot'),
    loading: t('Загрузка диалогов', 'Loading conversations'),
    filter: t('Фильтр диалогов', 'Filter conversations'),
    retry: t('Повторить', 'Retry'),
    account: t('Клиент', 'Customer'),
  }
  const today = new Date()
  const date = new Intl.DateTimeFormat(locale, { day: 'numeric', month: 'short' })
  const time = new Intl.DateTimeFormat(locale, { hour: '2-digit', minute: '2-digit' })
  const accountFor = (row: DialogDto) =>
    row.type === 'private' && row.clientIds.length === 1 ? people.get(row.clientIds[0]) : undefined
  const loadingAccount = (row: DialogDto) =>
    row.type === 'private' &&
    row.clientIds.length === 1 &&
    !accountFor(row) &&
    (loadingClients || pendingAccounts.has(row.clientIds[0]))
  const nameFor = (row: DialogDto) =>
    row.type === 'group'
      ? labels.group
      : accountFor(row)?.displayName || accountFor(row)?.phone || labels.unnamed
  const q = search.trim().toLocaleLowerCase(locale)
  const visible = rows.filter((row) => {
    if (!q) return true
    const account = accountFor(row)
    return [nameFor(row), account?.phone, account?.email].some((value) =>
      value?.toLocaleLowerCase(locale).includes(q),
    )
  })
  const firstId = rows[0]?.id
  useEffect(() => {
    // A split view has room for the latest conversation. On a phone a plain
    // inbox URL opens the list, unless we came directly from an account.
    if (!selectedId && firstId && !q && !blocked && (split || clientId)) {
      navigate(studioPath(serviceId, { section: 'dialogs', clientId, dialogId: firstId }), {
        replace: true,
      })
    }
  }, [selectedId, firstId, q, blocked, split, clientId, serviceId])
  useEffect(() => {
    const reset = () => {
      setSearch('')
      setCardPreference(undefined)
    }
    window.addEventListener('popstate', reset)
    return () => window.removeEventListener('popstate', reset)
  }, [])
  const active = selectedDialog(visible, selectedId)
  const back = () =>
    navigate(studioPath(serviceId, { section: 'dialogs', blocked }), { replace: true })
  const searching = !!q && !visible.length && rows.some(loadingAccount)
  const showChat = !!active || (!q && !!(selectedId || (clientId && dialogs.isPending)))
  const opening =
    dialogs.isPending ||
    lookup?.isPending ||
    searching ||
    (!selectedId && firstId && !q && !blocked && (split || clientId))
  const clientLabel = clientId && (people.get(clientId)?.displayName || labels.account)
  function filter(blocked: boolean) {
    navigate(studioPath(serviceId, { section: 'dialogs', clientId, blocked }))
  }
  function openConversation(id: string) {
    if (!wide) setCardPreference(undefined)
    navigate(studioPath(serviceId, { ...route, dialogId: id }))
  }

  return (
    <div className={s.inbox} ref={inbox} data-chat={showChat}>
      <aside className={s.queue}>
        <header className={s.top}>
          <button className={s.nav} aria-label={t('Открыть меню', 'Open menu')} onClick={onMenu}>
            <Icon name="menu" />
          </button>
          <h1>{labels.title}</h1>
          <Popover.Root>
            <Popover.Trigger className={s.icon} title={labels.filter} aria-label={labels.filter}>
              <Icon name="filter" />
            </Popover.Trigger>
            <Popover.Content
              align="start"
              sideOffset={6}
              collisionPadding={10}
              className={s.filter}
              aria-label={labels.filter}
            >
              <label>
                <input
                  type="checkbox"
                  checked={!!status}
                  onChange={(event) => filter(event.target.checked)}
                />
                {labels.blocked}
              </label>
            </Popover.Content>
          </Popover.Root>
        </header>
        <label className={s.search}>
          <Icon name="search" size={17} />
          <input
            ref={searchInput}
            type="search"
            autoComplete="off"
            aria-keyshortcuts="/"
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            onKeyDown={(event) => {
              if (event.key === 'Escape' && search) event.stopPropagation()
              if (event.key === 'Enter' && !event.nativeEvent.isComposing && visible.length) {
                event.preventDefault()
                openConversation(visible[0].id)
              }
            }}
            aria-label={t('Поиск диалогов', 'Search conversations')}
            placeholder={t('Имя, почта или телефон', 'Name, email or phone')}
          />
          {search ? (
            <button
              onClick={() => {
                setSearch('')
                searchInput.current?.focus()
              }}
              aria-label={t('Очистить', 'Clear')}
            >
              <Icon name="x" size={15} />
            </button>
          ) : (
            <kbd aria-hidden="true">/</kbd>
          )}
        </label>
        {(clientId || status || (q && limited)) && (
          <div className={s.filters}>
            {clientId && (
              <button
                onClick={() => navigate(studioPath(serviceId, { ...route, clientId: undefined }))}
                aria-label={t('Снять фильтр', 'Remove filter') + ' · ' + clientLabel}
              >
                {pendingAccounts.has(clientId) && !people.has(clientId) ? (
                  <Skeleton width={96} height={12} />
                ) : (
                  <span title={clientLabel}>{clientLabel}</span>
                )}
                <Icon name="x" size={13} />
              </button>
            )}
            {status && (
              <button
                onClick={() => filter(false)}
                aria-label={t('Снять фильтр', 'Remove filter') + ' · ' + labels.blocked}
              >
                <span>{labels.blocked}</span>
                <Icon name="x" size={13} />
              </button>
            )}
            {q && limited && (
              <span>
                {t('Поиск среди загруженных', 'Searching loaded conversations')} · {rows.length} /{' '}
                {total}
              </span>
            )}
          </div>
        )}
        <div className={s.list} aria-busy={dialogs.isPending || searching}>
          {!!accountErrors.length && (
            <button
              className={s.retry}
              onClick={() => accountErrors.forEach((a) => void a.refetch())}
            >
              {t('Не все имена загрузились. Повторить', 'Some names are missing. Retry')}
            </button>
          )}
          {dialogs.isPending || searching ? (
            <QueueLoading />
          ) : (
            !visible.length &&
            !dialogs.isError && (
              <p>
                {q || status
                  ? t('Ничего не найдено', 'No matches')
                  : t('Пока нет диалогов', 'No conversations yet')}
              </p>
            )
          )}
          {visible.map((row) => {
            const pending = loadingAccount(row)
            const name = nameFor(row)
            const when = row.lastMessageAt ?? row.created
            const recent = latest.get(row.id)
            const recipient = { serviceId, dialogId: row.id, clientId: row.clientIds[0] }
            const reply = drafts[draftKey(recipient, 'outbound')]
            const draft = reply ?? drafts[draftKey(recipient, 'inbound')]
            const preview =
              row.status === 'client_blocked_bot'
                ? labels.blocked
                : recent?.text ||
                  (recent?.fileIds?.length
                    ? t('Вложение', 'Attachment')
                    : accountFor(row)?.email || accountFor(row)?.phone)
            return (
              <StudioLink
                serviceId={serviceId}
                route={{ ...route, dialogId: row.id }}
                className={s.row}
                key={row.id}
                aria-current={row.id === active?.id ? 'true' : undefined}
                onFollow={() => openConversation(row.id)}
              >
                {pending ? (
                  <Skeleton width={40} height={40} radius="50%" />
                ) : (
                  <Avatar name={name} id={row.clientIds[0] || row.id} />
                )}
                <span className={s.summary}>
                  <span className={s.nameLine}>
                    {pending ? <Skeleton width="58%" height={13} /> : <b>{name}</b>}
                    {Number.isFinite(when?.getTime()) && (
                      <time>
                        {when.toDateString() === today.toDateString()
                          ? time.format(when)
                          : date.format(when)}
                      </time>
                    )}
                  </span>
                  {draft ? (
                    <span className={s.preview}>
                      {draft.sending
                        ? t('Отправляется…', 'Sending…')
                        : reply
                          ? t('Черновик', 'Draft')
                          : t('От лица клиента', 'As customer')}{' '}
                      · {draft.text || draft.attachments?.[0]?.file.name}
                    </span>
                  ) : row.status !== 'client_blocked_bot' &&
                    (loadingPreviews || (!recent && pending)) ? (
                    <PreviewLoading />
                  ) : (
                    preview && <span className={s.preview}>{preview}</span>
                  )}
                </span>
              </StudioLink>
            )
          })}
          {dialogs.isError && (
            <div className={s.center} role="alert">
              {t('Не удалось загрузить диалоги', 'Could not load conversations')}
              <button onClick={() => void dialogs.refetch()}>{labels.retry}</button>
            </div>
          )}
          {dialogs.hasNextPage && (
            <button
              className={s.retry}
              disabled={dialogs.isFetching}
              onClick={() => void dialogs.fetchNextPage()}
            >
              {dialogs.isFetchingNextPage ? (
                <span role="status" aria-label={labels.loading}>
                  <Skeleton width={82} height={17} />
                </span>
              ) : (
                t('Загрузить ещё', 'Load more')
              )}
            </button>
          )}
        </div>
      </aside>
      {active ? (
        <Conversation
          key={active.id}
          ownerId={ownerId}
          name={nameFor(active)}
          dialog={active}
          account={accountFor(active)}
          accountPending={loadingAccount(active)}
          back={back}
          showCard={cardPreference ?? wide}
          setShowCard={setCardPreference}
        />
      ) : opening ? (
        <ConversationLoading showCard={cardPreference ?? wide} />
      ) : (
        <div className={s.blank}>
          {lookup && !q ? (
            <div role="alert">
              <p>
                {lookup.isError
                  ? t('Не удалось загрузить диалог', 'Could not load conversation')
                  : t(
                      'Диалог недоступен или удалён',
                      'This conversation is unavailable or has been deleted',
                    )}
              </p>
              {lookup.isError && (
                <button className={s.retry} onClick={() => void lookup.refetch()}>
                  {labels.retry}
                </button>
              )}
              <button className={s.retry} onClick={back}>
                {t('К диалогам', 'Back to conversations')}
              </button>
            </div>
          ) : (
            t('Выберите диалог', 'Select a conversation')
          )}
        </div>
      )}
    </div>
  )
}

function Conversation({
  ownerId,
  dialog,
  account,
  accountPending,
  name,
  back,
  showCard,
  setShowCard,
}: {
  ownerId: string
  dialog: DialogDto
  account?: ServiceClientDto
  accountPending: boolean
  name: string
  back: () => void
  showCard: boolean
  setShowCard: (visible: boolean) => void
}) {
  const { t } = useLocale()
  const { serviceId, id } = dialog
  const { history, earlier, messages } = useHistory(serviceId, id)
  const card = showCard && !!account
  const cardTitle = t('Карточка клиента', 'Customer details')
  const reason = replyRestriction(dialog, account)
  const unavailable =
    reason === 'bot'
      ? t('Клиент заблокировал бота', 'The customer blocked the bot')
      : reason === 'recipient'
        ? t('Нет данных о получателе', 'Recipient unavailable')
        : reason === 'blocked'
          ? t('Клиент заблокирован в сервисе', 'This customer is blocked')
          : reason === 'restricted'
            ? t(
                'Отправка сообщений этому клиенту ограничена',
                'Messaging this customer is restricted',
              )
            : undefined
  useEffect(() => {
    if (!card) return
    const close = (event: KeyboardEvent) => {
      if (event.key === 'Escape' && !event.defaultPrevented) setShowCard(false)
    }
    window.addEventListener('keydown', close)
    return () => window.removeEventListener('keydown', close)
  }, [card, setShowCard])

  return (
    <>
      <section className={s.chat}>
        <header className={s.top}>
          <button
            className={s.back}
            onClick={back}
            aria-label={t('К диалогам', 'Back to conversations')}
          >
            <Icon name="back" />
          </button>
          {accountPending ? (
            <SubjectLoading />
          ) : (
            <div className={s.subject}>
              <Avatar name={name} id={account?.clientId || dialog.id} size={35} />
              <div>
                {account ? (
                  <button
                    className={s.chatName}
                    aria-expanded={card}
                    onClick={() => setShowCard(!showCard)}
                  >
                    <b>{name}</b>
                  </button>
                ) : (
                  <b>{name}</b>
                )}
                {(account?.phone || account?.email) && (
                  <small>{account.phone || account.email}</small>
                )}
              </div>
            </div>
          )}
          {account && <ClientActions account={account} name={name} />}
          {account && (
            <button
              className={s.cardToggle}
              onClick={() => setShowCard(!showCard)}
              title={cardTitle}
              aria-label={cardTitle}
              aria-expanded={card}
            >
              <Icon name="side" />
            </button>
          )}
        </header>
        {(history.isError || history.data?.deliveryUnavailable) && (
          <div className={s.error} role="alert">
            {history.isError
              ? t('Не удалось обновить историю', 'Could not refresh history')
              : t('Не удалось обновить статус доставки', 'Could not refresh delivery status')}
            <button onClick={() => void history.refetch()}>{t('Повторить', 'Retry')}</button>
          </div>
        )}
        {history.data ? (
          <MessageTimeline
            serviceId={serviceId}
            messages={messages}
            hasEarlier={history.data.total > messages.length}
            loadingEarlier={earlier.isPending}
            loadEarlier={() => earlier.mutate(history.data)}
            earlierError={earlier.isError}
          />
        ) : history.isPending ? (
          <TimelineLoading />
        ) : (
          <div className={s.center} />
        )}
        {accountPending || (history.isPending && !unavailable) ? (
          <ComposerLoading />
        ) : unavailable ? (
          <p className={s.offline}>{unavailable}</p>
        ) : (
          history.data &&
          account && (
            <Composer
              key={account.clientId}
              serviceId={serviceId}
              dialogId={id}
              clientId={account.clientId}
              name={name}
            />
          )
        )}
      </section>
      {showCard && accountPending && <DetailLoading />}
      {card && (
        <>
          <button
            className={s.shade}
            aria-label={t('Скрыть карточку', 'Hide details')}
            onClick={() => setShowCard(false)}
          />
          <aside className={s.detail} aria-label={cardTitle}>
            <header className={s.top}>
              <h2>{t('Клиент', 'Customer')}</h2>
              <button
                className={s.icon}
                aria-label={t('Закрыть', 'Close')}
                onClick={() => setShowCard(false)}
              >
                <Icon name="x" />
              </button>
            </header>
            <div className={s.person}>
              <Avatar name={name} id={account.clientId} size={56} />
              <h2>{name}</h2>
            </div>
            {(account.phone || account.email) && (
              <dl className={s.facts}>
                {account.phone && (
                  <div>
                    <dt>{t('Телефон', 'Phone')}</dt>
                    <dd>{account.phone}</dd>
                  </div>
                )}
                {account.email && (
                  <div>
                    <dt>{t('Почта', 'Email')}</dt>
                    <dd>{account.email}</dd>
                  </div>
                )}
              </dl>
            )}
            {!reason && dialog.status === 'active' && (
              <PaymentCheck
                key={account.clientId}
                serviceId={serviceId}
                userId={ownerId}
                recipient={{ dialogId: id, clientId: account.clientId, name }}
              />
            )}
            <Payments clientName={name} clientId={account.clientId} serviceId={serviceId} />
          </aside>
        </>
      )}
    </>
  )
}
