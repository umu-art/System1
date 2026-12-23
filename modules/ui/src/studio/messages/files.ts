import { Configuration, FileApi } from 's1-ui-api'

const configuration = new Configuration({ basePath: '' })

export const filesApi = new FileApi(configuration)

export async function fileContentUrl(serviceId: string, id: string) {
  const { path, query } = await filesApi.getFileContentRequestOpts({ serviceId, id })
  return configuration.basePath + path + '?' + configuration.queryParamsStringify(query ?? {})
}
