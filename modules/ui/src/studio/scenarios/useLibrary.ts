import { skipToken, useQuery, useQueryClient } from '@tanstack/react-query'
import { useEffect, useMemo, useState } from 'react'
import { draftStorage, type Book } from './draftStorage'
import type { GraphData } from './lifecycle'

export function useLibrary(
  userId: string,
  serviceId: string,
  ready: boolean,
  live: Map<string, GraphData>,
) {
  const client = useQueryClient()
  const [error, setError] = useState(false)
  const library = useMemo(
    () => draftStorage(client, userId, serviceId, setError),
    [client, userId, serviceId],
  )
  const { data: book } = useQuery<Book>({
    queryKey: library.key,
    queryFn: skipToken,
    gcTime: Infinity,
  })
  useEffect(() => {
    if (ready) return library.listen(live)
  }, [library, ready, live])
  return {
    book,
    error,
    write: library.write,
    currentDraft: library.currentDraft,
    published: library.published,
  }
}
