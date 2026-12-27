import type { QueryClient } from '@tanstack/react-query'

export function hasPendingChanges(cache: QueryClient, ownerId: string) {
  return cache
    .getQueriesData({ queryKey: ['studio', ownerId] })
    .some(
      ([key, data]) =>
        (key[3] === 'publishing' && data === true) ||
        (key[3] === 'unapplied' && data instanceof Map && data.size > 0) ||
        (key[3] === 'local-edits' &&
          data instanceof Map &&
          [...data.values()].some((v) => v.status !== 'device')),
    )
}
