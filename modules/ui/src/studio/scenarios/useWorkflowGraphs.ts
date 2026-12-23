import { useQueries, useQuery } from '@tanstack/react-query'
import { useCallback } from 'react'
import type { WorkflowBlockDto } from 's1-ui-api'
import { workflowsApi, workflowBlocksApi } from '@/studio/api'
import { useLocale } from '@/studio/locale'
import { readGraph } from './workflow'

export function useWorkflowGraphs(serviceId: string, userId: string, enabled = true) {
  const { locale } = useLocale()
  const list = useQuery({
    queryKey: ['studio', userId, serviceId, 'scenarios'],
    enabled: enabled && Boolean(serviceId && userId),
    refetchOnWindowFocus: true,
    queryFn: async ({ signal }) => {
      const result = await workflowsApi.listWorkflows({ userId }, { signal })
      return result.workflows.filter((item) => item.serviceId === serviceId)
    },
  })
  const items = enabled ? (list.data ?? []) : []
  const select = useCallback((blocks: WorkflowBlockDto[]) => readGraph(blocks, locale), [locale])
  const graphs = useQueries({
    queries: items.map(({ workflowId }) => ({
      queryKey: ['studio', userId, serviceId, 'scenarios', workflowId],
      staleTime: 30_000,
      refetchOnWindowFocus: true,
      queryFn: async ({ signal }: { signal: AbortSignal }) => {
        const result = await workflowBlocksApi.listWorkflowBlocks(
          { userId, workflowId },
          { signal },
        )
        if (result.serviceId !== serviceId || !Array.isArray(result.blocks))
          throw new Error('Invalid graph')
        return result.blocks
      },
      select,
    })),
  })
  return { list, items, graphs }
}
