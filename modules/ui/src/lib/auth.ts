import { useQuery, useQueryClient } from '@tanstack/react-query'
import { ResponseError, type OwnerDto } from 's1-ui-api'
import { authApi } from '@/lib/api'
import { queryKeys } from '@/lib/query-keys'
import { navigate } from '@/lib/router'

// useMe возвращает владельца, который вошёл, или null, если /api/owners/me ответил 401.
export function useMe() {
  return useQuery({
    queryKey: queryKeys.me(),
    queryFn: async (): Promise<OwnerDto | null> => {
      try {
        return await authApi.getMe()
      } catch (err) {
        if (err instanceof ResponseError && err.response.status === 401) return null
        throw err
      }
    },
    retry: false,
    staleTime: Infinity,
  })
}

export function useLogout() {
  const queryClient = useQueryClient()
  return async () => {
    try {
      await authApi.logout()
    } finally {
      queryClient.clear()
      queryClient.setQueryData(queryKeys.me(), null)
      navigate('/login', { replace: true })
    }
  }
}
