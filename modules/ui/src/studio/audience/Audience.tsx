import { useInfiniteQuery } from '@tanstack/react-query'
import { useMemo, useRef, useState } from 'react'
import type { ServiceClientDto } from 's1-ui-api'
import { Avatar } from '@/studio/Avatar'
import { ClientActions } from '@/studio/ClientActions'
import { clientsApi, nextPage } from '@/studio/api'
import { useLocale } from '@/studio/locale'
import { StudioLink } from '../StudioLink'
import { Icon } from '../Icon'
import styles from './Audience.module.css'

interface AudienceProps {
  serviceId: string
  onMenu: () => void
}

function useLabels() {
  const { t } = useLocale()
  return {
    title: t('Аудитория', 'Audience'),
    menu: t('Открыть меню', 'Open menu'),
    client: t('Клиент', 'Customer'),
    unnamed: t('Без имени', 'Unnamed customer'),
    blockedOnly: t('Заблокированные', 'Blocked only'),
    reset: t('Сбросить поиск и фильтры', 'Clear search and filters'),
    blocked: t('Заблокирован в сервисе', 'Blocked in this service'),
    created: t('Дата добавления', 'Date added'),
    search: t('Поиск по имени, телефону или почте', 'Search by name, phone or email'),
    loaded: t('Поиск среди загруженных', 'Searching loaded customers'),
    of: t('из', 'of'),
    clear: t('Очистить поиск', 'Clear search'),
    dialogs: t('Открыть диалоги', 'Open conversations'),
    next: t('Загрузить ещё', 'Load more'),
    loading: t('Загружаем клиентов…', 'Loading customers…'),
    noService: t(
      'Выберите сервис, чтобы увидеть клиентов',
      'Select a service to view its customers',
    ),
    empty: t('Здесь появятся клиенты', 'Your customers will appear here'),
    noBlocked: t('Нет заблокированных клиентов', 'No blocked customers'),
    noMatch: t('Никого не нашли', 'No matching customers'),
    noLoadedMatch: t(
      'Среди загруженных клиентов совпадений нет',
      'No matches in the loaded customers',
    ),
    error: t('Не удалось загрузить клиентов', 'Could not load customers'),
    nextError: t('Не удалось загрузить следующую страницу', 'Could not load the next page'),
    retry: t('Повторить', 'Try again'),
  }
}

function normalize(value: string) {
  return value.toLowerCase().replaceAll('ё', 'е').trim()
}

function matches(client: ServiceClientDto, query: string) {
  const text = normalize([client.displayName, client.email, client.phone].join(' '))
  if (query.split(/\s+/).every((word) => text.includes(word))) return true
  const digits = query.replace(/\D/g, '')
  return Boolean(
    digits && /^[\d\s()+-]+$/.test(query) && client.phone?.replace(/\D/g, '').includes(digits),
  )
}

export function Audience(props: AudienceProps) {
  return <ClientList key={props.serviceId} {...props} />
}

function ClientList({ serviceId, onMenu }: AudienceProps) {
  const { locale } = useLocale()
  const labels = useLabels()
  const [blockedOnly, setBlockedOnly] = useState(false)
  const [search, setSearch] = useState('')
  const searchField = useRef<HTMLInputElement>(null)
  const query = normalize(search)
  const date = useMemo(() => new Intl.DateTimeFormat(locale, { dateStyle: 'medium' }), [locale])
  const list = useInfiniteQuery({
    queryKey: ['studio', 'audience', serviceId, blockedOnly ? 'blocked' : 'all'],
    enabled: Boolean(serviceId),
    initialPageParam: 0,
    queryFn: ({ pageParam, signal }) =>
      clientsApi.listClients(
        { serviceId, blocked: blockedOnly ? true : undefined, page: pageParam, size: 100 },
        { signal },
      ),
    getNextPageParam: nextPage,
  })
  const clients = useMemo(() => {
    const unique = new Map<string, ServiceClientDto>()
    for (const page of list.data?.pages ?? []) {
      for (const client of page.items) {
        if (client.serviceId === serviceId && (!blockedOnly || client.blocked)) {
          unique.set(client.clientId, client)
        }
      }
    }
    return [...unique.values()]
  }, [list.data, serviceId, blockedOnly])
  const rows = query ? clients.filter((client) => matches(client, query)) : clients
  const total = list.data?.pages.at(-1)?.total
  const showFilter = blockedOnly || list.hasNextPage || clients.some((client) => client.blocked)
  const noClients = list.isSuccess && total === 0 && !blockedOnly && !query

  return (
    <section className={styles.page}>
      <header className={styles.header}>
        <button type="button" className={styles.menu} onClick={onMenu} aria-label={labels.menu}>
          <Icon name="menu" />
        </button>
        <h1>{labels.title}</h1>
        <span aria-live="polite">
          {total !== undefined && (
            <>
              {query && rows.length !== total && (
                <>
                  {rows.length.toLocaleString(locale)} {labels.of}{' '}
                </>
              )}
              {total.toLocaleString(locale)}
            </>
          )}
        </span>
      </header>
      {noClients ? (
        <div className={styles.blank} role="status">
          <span className={styles.itemIcon}>
            <Icon name="users" size={22} />
          </span>
          <h2>{labels.empty}</h2>
        </div>
      ) : (
        <div className={styles.scroll}>
          <div className={styles.content}>
            {serviceId && (
              <div className={styles.controls}>
                <div className={styles.search}>
                  <label>
                    <Icon name="search" size={16} />
                    <input
                      ref={searchField}
                      type="search"
                      autoComplete="off"
                      value={search}
                      placeholder={labels.search}
                      aria-label={labels.search}
                      onChange={(event) => setSearch(event.target.value)}
                    />
                  </label>
                  {search && (
                    <button
                      type="button"
                      className={styles.clear}
                      aria-label={labels.clear}
                      onClick={() => {
                        setSearch('')
                        searchField.current?.focus()
                      }}
                    >
                      <Icon name="x" size={16} />
                    </button>
                  )}
                </div>
                {showFilter && (
                  <button
                    type="button"
                    className={styles.filter}
                    aria-pressed={blockedOnly}
                    onClick={() => setBlockedOnly(!blockedOnly)}
                  >
                    {labels.blockedOnly}
                    {blockedOnly && <Icon name="x" size={14} />}
                  </button>
                )}
              </div>
            )}
            {list.isPending && (
              <div role="status" className={styles.blank}>
                {serviceId ? labels.loading : labels.noService}
              </div>
            )}
            {list.isError && !list.isFetchNextPageError && (
              <div role="alert" className={styles.failure}>
                {labels.error}
                <button
                  type="button"
                  className={styles.button}
                  disabled={list.isFetching}
                  onClick={() => void list.refetch()}
                >
                  {labels.retry}
                </button>
              </div>
            )}
            {query && list.hasNextPage && (
              <p className={styles.scope} role="status">
                {labels.loaded} · {clients.length.toLocaleString(locale)} {labels.of}{' '}
                {total?.toLocaleString(locale)}
              </p>
            )}
            {(list.isSuccess || rows.length > 0) && (
              <div className={styles.head}>
                <span>{labels.client}</span>
                <span>{labels.created}</span>
              </div>
            )}
            {!list.isError && !list.isPending && rows.length === 0 && (
              <div className={styles.blank} role="status">
                <h2>
                  {blockedOnly && !query
                    ? labels.noBlocked
                    : query && list.hasNextPage
                      ? labels.noLoadedMatch
                      : labels.noMatch}
                </h2>
                {(query || blockedOnly) && (
                  <button
                    type="button"
                    className={styles.button}
                    onClick={() => {
                      setSearch('')
                      setBlockedOnly(false)
                      searchField.current?.focus()
                    }}
                  >
                    {labels.reset}
                  </button>
                )}
              </div>
            )}
            {rows.map((client) => {
              const name = client.displayName.trim() || labels.unnamed
              const contact = [client.phone, client.email]
                .filter((value) => value && value !== name)
                .join(' · ')
              const created = Number.isFinite(client.created?.getTime())
                ? date.format(client.created)
                : '—'
              return (
                <div key={client.clientId} className={styles.row}>
                  <StudioLink
                    serviceId={serviceId}
                    route={{ section: 'dialogs', clientId: client.clientId }}
                    className={styles.open}
                  >
                    <span className={styles.person}>
                      <Avatar id={client.clientId} name={name} size={35} />
                      <span className={styles.identity}>
                        <b>{name}</b>
                        {contact && <span>{contact}</span>}
                        {client.blocked && <span>{labels.blocked}</span>}
                      </span>
                    </span>
                    <span className={styles.created}>{created}</span>
                    <span className={styles.action}>{labels.dialogs}</span>
                  </StudioLink>
                  <div className={styles.actions}>
                    <ClientActions account={client} name={name} />
                  </div>
                </div>
              )
            })}
            {list.hasNextPage && (!list.isError || list.isFetchNextPageError) && (
              <div className={styles.more}>
                {list.isFetchNextPageError && <span role="alert">{labels.nextError}</span>}
                <button
                  type="button"
                  className={styles.button}
                  disabled={list.isFetching}
                  onClick={() => void list.fetchNextPage()}
                >
                  {list.isFetchingNextPage
                    ? labels.loading
                    : list.isFetchNextPageError
                      ? labels.retry
                      : labels.next}
                </button>
              </div>
            )}
          </div>
        </div>
      )}
    </section>
  )
}
