import {
  BlockApi,
  ChannelApi,
  ClientApi,
  Configuration,
  DialogApi,
  MessageApi,
  SalesApi,
  ServiceApi,
  WorkflowApi,
} from 's1-ui-api'
import { fetchReportingUnauthorized } from '@/lib/session'

const config = new Configuration({ basePath: '', fetchApi: fetchReportingUnauthorized })

export const servicesApi = new ServiceApi(config)
export const clientsApi = new ClientApi(config)
export const dialogsApi = new DialogApi(config)
export const messagesApi = new MessageApi(config)
export const channelsApi = new ChannelApi(config)
export const salesApi = new SalesApi(config)
export const workflowsApi = new WorkflowApi(config)
export const workflowBlocksApi = new BlockApi(config)

export function nextPage({
  page,
  size,
  total,
  items,
}: {
  page: number
  size: number
  total: number
  items: unknown[]
}) {
  return items.length && size > 0 && (page + 1) * size < total ? page + 1 : undefined
}
