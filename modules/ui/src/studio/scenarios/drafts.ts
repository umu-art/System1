import type { WorkflowBlockDto as Block } from 's1-ui-api'
import { keyOf, type Draft, type GraphData } from './lifecycle.ts'
import { object, readJSON, type Fields } from './blocks/shared.ts'

// Earlier drafts referenced some blocks in the published graph by digest.
// Resolve these only when reading an old snapshot. New drafts are self-contained.
type Reference = { id: string; type: string; digest: string; changes?: Fields }
type Snapshot = { base: (Block | Reference)[] | null; blocks: (Block | Reference)[] }
export type RecordData = Snapshot & { revision: string }
type Restored = { draft: Draft; missing: string[] }

// Keep the exact wire representation, including lossless JSON and $secret
// references. Form state, credential values and undo history are not part of the DTO.
function plain({ id, type, metadata }: Block): Block {
  if (
    !id ||
    typeof id !== 'string' ||
    !type ||
    typeof type !== 'string' ||
    typeof metadata !== 'string'
  )
    throw Error('Invalid block')
  const data: unknown = JSON.parse(metadata)
  if (object(data) !== data) throw Error('Invalid metadata')
  return { id, type, metadata }
}

export function pack({ base, blocks }: Draft) {
  return { base: base?.map(plain) ?? null, blocks: blocks.map(plain) }
}

async function digest(b: Block) {
  const bytes = new TextEncoder().encode(keyOf(b))
  const hash = await crypto.subtle.digest('SHA-256', bytes)
  return Array.from(new Uint8Array(hash), (x) => x.toString(16).padStart(2, '0')).join('')
}

function legacyChange(key: string, value: unknown) {
  if (key === 'headers') {
    if (value === null) return true
    return (
      typeof value === 'object' &&
      !Array.isArray(value) &&
      Object.entries(value).every(([name, v]) => {
        if (!/^[a-zA-Z0-9_-]{1,128}$/.test(name)) return false
        if (v === null) return true
        const binding = object(v)
        return (
          typeof binding.$secret === 'string' &&
          /^[a-z][a-z0-9_-]{0,63}$/.test(binding.$secret) &&
          Object.keys(binding).every((k) => k === '$secret' || k === 'prefix') &&
          (binding.prefix === undefined ||
            binding.prefix === 'Bearer ' ||
            binding.prefix === 'Basic ')
        )
      })
    )
  }
  return ['on', 'onError', 'method', 'timeout_ms', 'retry', 'interval_ms', 'deadline_ms'].includes(
    key,
  )
}

export async function unpack(saved: Snapshot, live: GraphData | null): Promise<Restored> {
  if (!Array.isArray(saved.blocks) || !(saved.base === null || Array.isArray(saved.base)))
    throw Error('Invalid draft')
  const missing = new Set<string>()
  const byId = new Map(live?.map((block) => [block.id, block]))
  const hashes = new Map<string, Promise<string>>()
  async function read(item: Block | Reference): Promise<Block> {
    if (!item || typeof item.id !== 'string' || !item.id || typeof item.type !== 'string')
      throw Error('Invalid block')
    if ('metadata' in item) return plain(item)
    if (typeof item.digest !== 'string' || !/^[0-9a-f]{64}$/.test(item.digest))
      throw Error('Invalid reference')
    const current = byId.get(item.id)
    if (current && current.type === item.type) {
      if (!hashes.has(item.id)) hashes.set(item.id, digest(current))
      if (item.digest === (await hashes.get(item.id))) {
        if (!item.changes) return current
        if (!['http', 'poll_http'].includes(item.type) || object(item.changes) !== item.changes)
          throw Error('Invalid request')
        const data = object(readJSON(current.metadata))
        for (const [key, value] of Object.entries(item.changes)) {
          if (!legacyChange(key, value)) throw Error('Invalid request field')
          if (value === null) delete data[key]
          else if (key === 'headers') {
            const headers = new Map(Object.entries(object(data.headers)))
            for (const [name, binding] of Object.entries(object(value))) {
              if (binding === null) headers.delete(name)
              else headers.set(name, binding)
            }
            data.headers = Object.fromEntries(headers)
          } else data[key] = value
        }
        return { id: item.id, type: item.type, metadata: JSON.stringify(data) }
      }
    }
    missing.add(item.id)
    return { id: item.id, type: item.type, metadata: '' }
  }
  async function graph(rows: Snapshot['blocks']) {
    if (new Set(rows.map((b) => b?.id)).size !== rows.length) throw Error('Duplicate block')
    return Promise.all(rows.map(read))
  }
  const base = saved.base ? await graph(saved.base) : null
  const blocks = await graph(saved.blocks)
  return { draft: { base, blocks, past: base ? [base] : [], future: [] }, missing: [...missing] }
}

export function prefix(userId: string, serviceId: string) {
  return 's1:workflow:2:' + encodeURIComponent(userId) + ':' + encodeURIComponent(serviceId) + ':'
}

export function recoveries(key: string, onInvalid: () => void, storage: Storage = localStorage) {
  const result = new Map<string, RecordData>()
  for (let i = 0; i < storage.length; i++) {
    const name = storage.key(i)
    if (!name?.startsWith(key)) continue
    const id = name.slice(key.length)
    if (!/^[a-f0-9-]{36}$/i.test(id)) continue
    try {
      const data = JSON.parse(storage.getItem(name) ?? '')
      if (typeof data?.revision !== 'string' || !data.revision) throw Error('Invalid revision')
      result.set(id, data)
    } catch {
      onInvalid()
    }
  }
  return result
}
