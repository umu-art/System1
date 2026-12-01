import type { DialogStatus } from 's1-ui-api'

export type ClientQueryFilter = 'all' | 'blocked' | 'restricted'

export const queryKeys = {
  owners: () => ['owners'] as const,
  services: (ownerId?: string) =>
    ownerId ? (['services', ownerId] as const) : (['services'] as const),
  channels: (serviceId: string) => ['channels', serviceId] as const,
  channel: (id: string) => ['channel', id] as const,
  clients: (serviceId: string, filter: ClientQueryFilter = 'all') =>
    ['clients', serviceId, filter] as const,
  dialogs: (
    serviceId: string,
    opts?: { status?: DialogStatus | ''; clientId?: string | null },
  ) => ['dialogs', serviceId, opts?.status || '', opts?.clientId || ''] as const,
  messages: (serviceId: string, dialogId: string) =>
    ['messages', serviceId, dialogId] as const,
}
