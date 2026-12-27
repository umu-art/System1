import assert from 'node:assert/strict'
import test from 'node:test'
import { ResponseError } from 's1-ui-api'
import {
  fetchReportingUnauthorized,
  isSessionExpired,
  onUnauthorized,
} from '../src/lib/session.ts'

const failure = (status) => async () => {
  throw new ResponseError(new Response(null, { status }))
}

test('only a 401 response is reported, and the caller still receives it', async (t) => {
  const window = new EventTarget()
  globalThis.window = window
  t.after(() => delete globalThis.window)
  let reports = 0
  const stop = onUnauthorized(() => reports++)
  for (const status of [200, 403, 404, 409, 500]) {
    window.fetch = async () => new Response(null, { status })
    assert.equal((await fetchReportingUnauthorized('/api')).status, status)
  }
  assert.equal(reports, 0)
  window.fetch = async () => new Response(null, { status: 401 })
  assert.equal((await fetchReportingUnauthorized('/api')).status, 401)
  assert.equal(reports, 1)
  stop()
  await fetchReportingUnauthorized('/api')
  assert.equal(reports, 1)
})

test('the session expires only when the owner request itself answers 401', async () => {
  assert.equal(await isSessionExpired(failure(401)), true)
  assert.equal(await isSessionExpired(async () => ({ id: 'owner' })), false)
  assert.equal(await isSessionExpired(failure(500)), false)
  assert.equal(
    await isSessionExpired(async () => {
      throw new TypeError('offline')
    }),
    false,
  )
})
