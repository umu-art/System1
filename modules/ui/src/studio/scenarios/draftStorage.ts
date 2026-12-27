import type { QueryClient } from '@tanstack/react-query'
import { pack, prefix, recoveries, unpack } from './drafts.ts'
import type { Draft, GraphData } from './lifecycle.ts'

type Entry = {
  draft: Draft
  status: 'saving' | 'device' | 'memory'
  missing: string[]
  revision?: string
}
export type Book = Map<string, Entry>

// Serialize comparison and replacement across browser tabs where Web Locks
// are available. Another edit may arrive while this one waits for the lock.
async function locked(record: string, change: () => void) {
  if (globalThis.navigator?.locks) await navigator.locks.request(record, change)
  else change()
}

function revision(record: string) {
  const raw = localStorage.getItem(record)
  if (raw === null) return
  const saved = JSON.parse(raw)
  if (typeof saved?.revision !== 'string' || !saved.revision) throw Error('Invalid revision')
  return saved.revision as string
}

export function draftStorage(
  client: QueryClient,
  userId: string,
  serviceId: string,
  report: (error: boolean) => void,
) {
  const scope = ['studio', userId, serviceId]
  const key = [...scope, 'local-edits']
  const storage = prefix(userId, serviceId)
  const publishedKey = storage + 'published'
  const lastSeen = [...scope, 'publication-marker']
  const removing = new Map<string, string>()
  const cache = () => client.getQueryData<Book>(key)
  const current = (id: string) => cache()?.get(id)

  function set(id: string, value: Entry | null) {
    client.setQueryData<Book>(key, (old) => {
      const next = new Map(old)
      if (value) next.set(id, value)
      else next.delete(id)
      return next
    })
  }

  // Reconcile after navigating back as well as on storage events. A local
  // edit in progress takes precedence over any delayed restore.
  async function restore(live: Map<string, GraphData>, active: () => boolean) {
    const before = cache()
    const next = new Map(before)
    let damaged = false
    try {
      const saved = recoveries(storage, () => {
        damaged = true
      })
      for (const [id, entry] of next) {
        if (
          entry.status === 'device' &&
          !saved.has(id) &&
          localStorage.getItem(storage + id) === null
        )
          next.delete(id)
      }
      for (const [id, record] of saved) {
        if (removing.get(id) === record.revision) continue
        const entry = before?.get(id)
        if (
          entry &&
          (entry.status !== 'device' ||
            (entry.revision === record.revision && !entry.missing.length))
        )
          continue
        try {
          const restored = await unpack(record, live.get(id) ?? null)
          if (!active()) return
          if (removing.get(id) === record.revision || revision(storage + id) !== record.revision)
            continue
          next.set(id, { ...restored, status: 'device', revision: record.revision })
        } catch {
          damaged = true
        }
      }
    } catch {
      damaged = true
    }
    if (!active()) return
    // A write or discard may have happened while checking a server reference.
    const now = cache()
    if (now !== before) {
      for (const id of new Set([...(now?.keys() ?? []), ...(before?.keys() ?? [])])) {
        const entry = now?.get(id)
        if (entry === before?.get(id)) continue
        if (entry) next.set(id, entry)
        else next.delete(id)
      }
    }
    if (!now || now.size !== next.size || [...next].some(([id, entry]) => entry !== now.get(id)))
      client.setQueryData<Book>(key, next)
    report(damaged)
  }

  function currentDraft(id: string) {
    const entry = current(id)
    if (entry?.status === 'device') {
      // A storage event may still be queued while a publication is starting.
      try {
        if (entry.revision !== revision(storage + id)) return
      } catch {
        report(true)
        return
      }
    }
    return entry?.draft
  }

  async function discard(id: string, sent: Draft | undefined) {
    const entry = current(id)
    if (!entry || entry.draft !== sent) return
    const record = storage + id
    set(id, null)
    if (!entry.revision) return
    removing.set(id, entry.revision)
    try {
      await locked(record, () => {
        if (revision(record) === entry.revision) localStorage.removeItem(record)
      })
    } catch {
      report(true)
      if (!current(id) && cache()) set(id, { ...entry, status: 'memory' })
    } finally {
      if (removing.get(id) === entry.revision) removing.delete(id)
    }
  }

  async function write(id: string, draft: Draft | null) {
    const previous = current(id)
    if (!draft) return discard(id, previous?.draft)
    const record = storage + id
    const entry: Entry = { draft, missing: [], status: 'saving', revision: previous?.revision }
    set(id, entry)
    try {
      const stamp = crypto.randomUUID()
      const value = JSON.stringify({ ...pack(draft), revision: stamp })
      await locked(record, () => {
        if (current(id) !== entry || revision(record) !== entry.revision) return
        localStorage.setItem(record, value)
        set(id, { ...entry, status: 'device', revision: stamp })
      })
    } catch {
      // The browser may deny storage or run out of quota. Keep the last
      // restorable draft and the newer in-memory edits until explicit discard.
    }
    if (current(id) === entry) set(id, { ...entry, status: 'memory' })
  }

  async function published(id: string, sent: Draft) {
    await discard(id, sent)
    // Notify even if there is no durable draft, or a later edit superseded it.
    try {
      const marker = crypto.randomUUID()
      localStorage.setItem(publishedKey, marker)
      client.setQueryData(lastSeen, marker)
    } catch {
      // The normal server refetch on focus remains available.
    }
  }

  function listen(live: Map<string, GraphData>) {
    let generation = 0
    function reload() {
      const version = ++generation
      void restore(live, () => version === generation)
    }
    // This workspace may have been unmounted when a different tab published.
    function checkRelease() {
      try {
        const marker = localStorage.getItem(publishedKey) ?? ''
        const previous = client.getQueryData<string>(lastSeen)
        if (marker === previous) return
        client.setQueryData(lastSeen, marker)
        if (cache()) void client.invalidateQueries({ queryKey: [...scope, 'scenarios'] })
      } catch {
        // The recovery pass reports inaccessible browser storage.
      }
    }
    function sync(event: StorageEvent) {
      if (event.key !== null && !event.key.startsWith(storage)) return
      if (event.key === publishedKey) checkRelease()
      reload()
    }
    window.addEventListener('storage', sync)
    checkRelease()
    reload()
    return () => {
      generation++
      window.removeEventListener('storage', sync)
    }
  }

  return { key, currentDraft, write, published, listen }
}
