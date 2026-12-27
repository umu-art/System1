import { Configuration, FileApi } from 's1-ui-api'
import { fetchReportingUnauthorized } from '@/lib/session'

const configuration = new Configuration({ basePath: '', fetchApi: fetchReportingUnauthorized })

export const filesApi = new FileApi(configuration)

export async function fileContentUrl(serviceId: string, id: string) {
  const { path, query } = await filesApi.getFileContentRequestOpts({ serviceId, id })
  return configuration.basePath + path + '?' + configuration.queryParamsStringify(query ?? {})
}
