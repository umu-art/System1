import { useMemo, useRef } from 'react'
import {
  useInfiniteQuery,
  useMutation,
  useQueries,
  useQuery,
  useQueryClient,
} from '@tanstack/react-query'
import { matchesDialog } from './model'
import {
  appendEarlier,
  checkedPage,
  historyKey,
  historyPageSize,
  refreshHistory,
  type History,
} from './history'
import { ResponseError, type DialogStatus, type MessageDto, type ServiceClientDto } from 's1-ui-api'
import { clientsApi, dialogsApi, messagesApi, nextPage } from '../api'

export function useInbox(
  serviceId: string,
  clientId?: string,
  status?: DialogStatus,
  selectedId?: string,
) {
  const dialogs = useInfiniteQuery({
    queryKey: ['studio', 'dialogs', serviceId, clientId, status],
    initialPageParam: 0,
    queryFn: ({ pageParam, signal }) =>
      dialogsApi.listDialogs(
        {
          serviceId,
          clientId,
          status,
          page: pageParam,
          size: 50,
        },
        { signal },
      ),
    getNextPageParam: nextPage,
    refetchOnWindowFocus: true,
    refetchInterval: 15_000,
  })
  const loaded = dialogs.data?.pages.flatMap((page) => page.items) ?? []
  const pageRows = Array.from(
    new Map(
      loaded
        .filter((row) => matchesDialog(row, serviceId, clientId, status))
        .map((row) => [row.id, row]),
    ).values(),
  )
  // Диалог из прямой ссылки может быть за пределами загруженных страниц.
  const needsLookup =
    !!selectedId && !dialogs.isPending && !pageRows.some((row) => row.id === selectedId)
  const lookup = useQuery({
    queryKey: ['studio', 'dialog', serviceId, selectedId],
    enabled: needsLookup,
    queryFn: async ({ signal }) => {
      if (!selectedId) return null
      try {
        const item = await dialogsApi.getDialog({ serviceId, id: selectedId }, { signal })
        if (item.id !== selectedId || item.serviceId !== serviceId) return null
        return item
      } catch (error) {
        if (error instanceof ResponseError && [403, 404].includes(error.response.status))
          return null
        throw error
      }
    },
    retry: false,
    refetchInterval: (query) => (query.state.data ? 15_000 : false),
  })
  const focused =
    needsLookup &&
    !lookup.isError &&
    lookup.data &&
    matchesDialog(lookup.data, serviceId, clientId, status)
      ? lookup.data
      : null
  const rows = focused ? [focused, ...pageRows] : pageRows
  const clients = useQuery({
    queryKey: ['studio', 'first-clients', serviceId],
    enabled: !clientId && rows.length > 0,
    queryFn: ({ signal }) => clientsApi.listClients({ serviceId, page: 0, size: 100 }, { signal }),
    staleTime: 30_000,
  })
  const people = new Map<string, ServiceClientDto>()
  for (const client of clients.data?.items ?? []) {
    if (client.serviceId === serviceId) people.set(client.clientId, client)
  }
  const ids = new Set(clientId ? [clientId] : [])
  if (!clients.isPending || clientId) {
    for (const row of rows) {
      if (row.clientIds.length === 1 && !people.has(row.clientIds[0])) ids.add(row.clientIds[0])
    }
  }
  const accountIds = Array.from(ids)
  const missing = useQueries({
    queries: accountIds.map((id) => ({
      queryKey: ['studio', 'account', serviceId, id],
      queryFn: async ({ signal }: { signal: AbortSignal }) => {
        const client = await clientsApi.getClient({ serviceId, id }, { signal })
        if (client.clientId !== id || client.serviceId !== serviceId)
          throw new Error('Invalid account')
        return client
      },
      staleTime: 60_000,
      retry: false,
    })),
  })
  for (const query of missing) {
    if (query.data) people.set(query.data.clientId, query.data)
  }

  const previews = useQuery({
    queryKey: ['studio', 'messages', serviceId, 'recent'],
    enabled: rows.length > 0 && !clientId,
    queryFn: ({ signal }) =>
      messagesApi.listMessages({ serviceId, page: 0, size: 100 }, { signal }),
    refetchOnWindowFocus: true,
    refetchInterval: 15_000,
    retry: false,
  })
  const latest = new Map<string, MessageDto>()
  for (const message of previews.data?.items ?? []) {
    if (!latest.has(message.dialogId)) latest.set(message.dialogId, message)
  }
  return {
    dialogs,
    lookup: needsLookup ? lookup : undefined,
    rows,
    people,
    latest,
    loadingPreviews: !clientId && previews.isPending,
    loadingClients: !clientId && clients.isPending,
    pendingAccounts: new Set(accountIds.filter((_, i) => missing[i].isPending)),
    accountErrors: missing.filter((q) => q.isError),
  }
}

export function useHistory(serviceId: string, dialogId: string) {
  const client = useQueryClient()
  const queryKey = historyKey(serviceId, dialogId)
  const pendingIndex = useRef(0)
  async function load(page: number, signal?: AbortSignal) {
    const result = await messagesApi.listMessages(
      { serviceId, dialogId, page, size: historyPageSize },
      { signal },
    )
    return checkedPage(result, dialogId)
  }
  const history = useQuery({
    queryKey,
    queryFn: async ({ signal }) => {
      const latest = await load(0, signal)
      const current = () => client.getQueryData<History>(queryKey)
      const next = refreshHistory(current(), latest)
      // At most one extra lookup per refresh for a delivery that scrolled off page zero.
      const pending = next.items
        .slice(latest.items.length)
        .filter((m) => m.deliveryStatus === 'pending')
      if (!pending.length) return next
      const { id } = pending[pendingIndex.current++ % pending.length]
      let update: MessageDto
      try {
        update = await messagesApi.getMessage({ serviceId, id }, { signal })
        if (update.id !== id || update.dialogId !== dialogId) throw new Error('Unexpected message')
      } catch (error) {
        if (signal.aborted) throw error
        return { ...refreshHistory(current(), latest), deliveryUnavailable: true }
      }
      const refreshed = refreshHistory(current(), latest)
      return { ...refreshed, items: refreshed.items.map((m) => (m.id === id ? update : m)) }
    },
    refetchOnWindowFocus: true,
    refetchInterval: (query) => {
      if (!query.state.data) return false
      return query.state.data.items.some((m) => m.deliveryStatus === 'pending') ? 3500 : 5_000
    },
  })
  const earlier = useMutation({
    mutationFn: (window: History) => load(Math.floor(window.items.length / historyPageSize)),
    onSuccess: (page, previous) => {
      client.setQueryData<History>(queryKey, (current) =>
        current && current.items.at(-1)?.id === previous.items.at(-1)?.id
          ? appendEarlier(current, page)
          : current,
      )
    },
  })
  const messages = useMemo(() => history.data?.items.toReversed() ?? [], [history.data])
  return { history, earlier, messages }
}
