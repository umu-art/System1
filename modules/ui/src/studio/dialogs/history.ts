import type { MessageDto, MessagePageDto } from 's1-ui-api'

export const historyPageSize = 100
export const historyKey = (serviceId: string, dialogId: string) =>
  ['studio', 'messages', serviceId, dialogId] as const

// A contiguous prefix of the server's newest-first list, independent of page boundaries.
export type History = Pick<MessagePageDto, 'items' | 'total'> & { deliveryUnavailable?: boolean }

export function checkedPage(page: MessagePageDto, dialogId: string) {
  if (page.items.some((item) => item.dialogId !== dialogId)) throw new Error('Unexpected dialog')
  return page
}

export function withSentMessage(current: History | undefined, message: MessageDto) {
  if (!current || current.items.some((item) => item.id === message.id)) return current
  return { ...current, items: [message, ...current.items], total: current.total + 1 }
}

export function refreshHistory(current: History | undefined, latest: MessagePageDto): History {
  const { items, total } = latest
  const boundary = items.at(-1)
  if (!current || !boundary || items.length >= total) return { items, total }
  const overlap = current.items.findIndex((item) => item.id === boundary.id)
  // After a long absence the two windows may be disjoint. Let the user load
  // the gap instead of presenting unrelated pages as a continuous conversation.
  if (overlap < 0) return { items, total }
  return { items: [...items, ...current.items.slice(overlap + 1)], total }
}

export function appendEarlier(current: History, page: MessagePageDto): History {
  const known = new Set(current.items.map((item) => item.id))
  const earlier = page.items.filter((item) => !known.has(item.id))
  return {
    ...current,
    items: [...current.items, ...earlier],
    total: Math.max(page.total, current.total),
  }
}
