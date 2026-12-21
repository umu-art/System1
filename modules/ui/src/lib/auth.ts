import { useQuery } from '@tanstack/react-query'
import { ResponseError, type OwnerDto } from 's1-ui-api'
import { toast } from 'sonner'
import { authApi } from '@/lib/api'
import { queryKeys } from '@/lib/query-keys'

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

export async function logout(errorMessage: string, onSignedOut?: () => void) {
  try {
    await authApi.logout()
  } catch {
    toast.error(errorMessage)
    return
  }
  onSignedOut?.()
  // A new document also drops the previous owner's API log and in-flight requests.
  window.location.replace('/login')
}
