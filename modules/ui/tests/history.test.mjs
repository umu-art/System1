import assert from 'node:assert/strict'
import test from 'node:test'
import {
  appendEarlier,
  checkedPage,
  historyPageSize,
  refreshHistory,
  withSentMessage,
} from '../src/studio/dialogs/history.ts'

const message = (id) => ({ id, dialogId: 'd' })
const items = (start, count) => Array.from({ length: count }, (_, i) => message(start - i))
const page = (total, n = 0) => ({
  items: items(total - n * historyPageSize, historyPageSize),
  total,
  page: n,
  size: historyPageSize,
})

test('refreshing the newest page preserves the history displaced by new arrivals', () => {
  let current = refreshHistory(undefined, page(1200))
  for (let i = 1; i < 10; i++) current = appendEarlier(current, page(1200, i))
  const refreshed = refreshHistory(current, page(1201))
  assert.deepEqual(refreshed.items, items(1201, 1001))
  const older = appendEarlier(refreshed, page(1201, 10))
  assert.deepEqual(older.items, items(1201, 1100))
})

test('an incoming message between sending and refreshing is not skipped or duplicated', () => {
  const cache = withSentMessage({ items: items(200, 200), total: 200 }, message(202))
  assert.equal(withSentMessage(cache, message(202)), cache)
  const refreshed = refreshHistory(cache, page(202))
  assert.deepEqual(refreshed.items, items(202, 202))
})

test('new delivery status wins even if the total has not changed or pages overlap', () => {
  const pending = { ...message(2), deliveryStatus: 'pending' }
  const sent = { ...message(2), deliveryStatus: 'sent' }
  const current = { items: [message(3), pending], total: 3 }
  const refreshed = refreshHistory(current, { items: [message(3), sent], total: 3 })
  const earlier = appendEarlier(refreshed, { items: [pending, message(1)], total: 3 })
  assert.deepEqual(earlier.items, [message(3), sent, message(1)])
})

test('after a gap, older messages can be fetched without joining disjoint histories', () => {
  const old = { items: items(200, 200), total: 200 }
  const fresh = refreshHistory(old, page(350))
  assert.deepEqual(fresh.items, items(350, 100))
  assert.deepEqual(appendEarlier(fresh, page(350, 1)).items, items(350, 200))
  assert.deepEqual(refreshHistory(old, { items: [], total: 0 }), { items: [], total: 0 })
})

test('a response for another conversation never enters the cache', () => {
  const response = page(100)
  assert.equal(checkedPage(response, 'd'), response)
  assert.throws(() => checkedPage(response, 'other'), /Unexpected dialog/)
})
