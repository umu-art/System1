import type { DialogStatus } from 's1-ui-api'

export type ClientQueryFilter = 'all' | 'blocked' | 'restricted'

export const queryKeys = {
  me: () => ['me'] as const,
  ownerContext: () => ['owner-context'] as const,
  owners: () => ['owners'] as const,
  services: (ownerId?: string) =>
    ownerId ? (['services', ownerId] as const) : (['services'] as const),
  copilotHistory: (serviceId: string) => ['copilot-history', serviceId] as const,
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
  blockManifest: () => ['block-manifest'] as const,
  workflows: (serviceId: string, userId?: string) =>
    ['workflows', serviceId, userId || ''] as const,
  workflowBlocks: (workflowId: string, userId?: string) =>
    ['workflow-blocks', workflowId, userId || ''] as const,
  workflowRuns: (
    serviceId: string,
    opts?: { workflowId?: string; dialogId?: string; status?: string },
  ) =>
    [
      'workflow-runs',
      serviceId,
      opts?.workflowId || '',
      opts?.dialogId || '',
      opts?.status || '',
    ] as const,
  workflowRun: (runId: string, userId?: string) => ['workflow-run', runId, userId || ''] as const,
}
