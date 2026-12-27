import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useState } from 'react'
import { ResponseError, type OwnerDto } from 's1-ui-api'
import { authApi, contextApi } from '@/lib/api'
import { queryKeys } from '@/lib/query-keys'
import { isSessionExpired, onUnauthorized } from '@/lib/session'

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

export function useExpiredOwnerId() {
  const queryClient = useQueryClient()
  const [expiredOwnerId, setExpiredOwnerId] = useState<string>()
  useEffect(() => {
    let checking = false
    return onUnauthorized(async () => {
      const owner = queryClient.getQueryData<OwnerDto | null>(queryKeys.me())
      if (!owner || checking) return
      checking = true
      const expired = await isSessionExpired(() => authApi.getMe())
      checking = false
      if (!expired || queryClient.getQueryData(queryKeys.me()) !== owner) return
      setExpiredOwnerId(owner.id)
      queryClient.setQueryData(queryKeys.me(), null)
    })
  }, [queryClient])
  return expiredOwnerId
}

export function useCanUseAdminOperations(): boolean {
  const query = useQuery({
    queryKey: queryKeys.ownerContext(),
    queryFn: () => contextApi.getContext(),
  })
  return query.data?.canUseAdminOperations === true
}

export async function logout(onSignedOut?: () => void) {
  await authApi.logout()
  onSignedOut?.()
  // A new document also drops the previous owner's API log and in-flight requests.
  window.location.replace('/login')
}
