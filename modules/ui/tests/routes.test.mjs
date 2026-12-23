import test from 'node:test'
import assert from 'node:assert/strict'
import {
  loginTargetFor,
  postLoginPath,
  readRoute,
  studioPath,
  returnPath,
} from '../src/studio/routes.ts'

const serviceId = 'fbffffff-1234-4567-abcd-000000000001'
const dialogId = 'b0000002-1234-4567-abcd-000000000002'
const clientId = 'c0000003-1234-4567-abcd-000000000003'
const workflowId = 'd0000004-1234-4567-abcd-000000000004'
const compact = (uuid) => Buffer.from(uuid.replaceAll('-', ''), 'hex').toString('base64url')
const base = '/app/' + compact(serviceId)

test('app entry and all object links round trip without depending on storage', () => {
  assert.deepEqual(readRoute('/app'), { section: 'dialogs' })
  assert.deepEqual(readRoute(base), { section: 'dialogs', serviceId })
  for (const route of [
    { section: 'dialogs' },
    { section: 'dialogs', dialogId },
    { section: 'dialogs', clientId },
    { section: 'dialogs', clientId, dialogId, blocked: true },
    { section: 'scenarios' },
    { section: 'scenarios', workflowId },
    { section: 'audience' },
    ...['keys', 'channels', 'payments'].map((tab) => ({ section: 'settings', tab })),
  ]) {
    const href = studioPath(serviceId, route)
    assert.deepEqual(readRoute(href), { serviceId, ...route })
    assert.equal(returnPath(href), href)
  }
  assert.equal(studioPath(serviceId, { section: 'settings' }), base + '/settings/channels')
  assert.deepEqual(readRoute(base + '/settings/'), {
    serviceId,
    section: 'settings',
    tab: 'channels',
  })
})

test('links encode all 16 UUID bytes as case-sensitive, unpadded Base64URL', () => {
  assert.equal(
    studioPath(serviceId, { section: 'audience' }),
    '/app/-____xI0RWerzQAAAAAAAQ/audience',
  )
  assert.equal(
    studioPath(serviceId, { section: 'dialogs', dialogId, clientId, blocked: true }),
    base + '/dialogs/' + compact(dialogId) + '?client=' + compact(clientId) + '&blocked=1',
  )
  assert.equal(studioPath(serviceId, { section: 'scenarios' }), base + '/workflows')
  assert.equal(
    studioPath(serviceId, { section: 'scenarios', workflowId }),
    base + '/workflows/' + compact(workflowId),
  )
  const other = '48000002-1234-4567-abcd-000000000002'
  assert.equal(compact(dialogId).toLowerCase(), compact(other).toLowerCase())
  assert.deepEqual(readRoute(base + '/dialogs/' + compact(other)), {
    section: 'dialogs',
    serviceId,
    dialogId: other,
  })
})

test('full UUIDs, old scenario links and mixed formats resolve to a single canonical URL', () => {
  const oldBase = '/app/' + serviceId.toUpperCase()
  assert.equal(returnPath(oldBase + '/scenarios'), base + '/workflows')
  for (const path of [
    oldBase + '/scenarios/' + workflowId.toUpperCase(),
    base + '/scenarios/' + compact(workflowId),
    oldBase + '/workflows/' + compact(workflowId),
    base + '/workflows/' + workflowId,
  ]) {
    assert.deepEqual(readRoute(path), { section: 'scenarios', serviceId, workflowId })
    assert.equal(returnPath(path), base + '/workflows/' + compact(workflowId))
  }
  for (const path of [
    oldBase + '/dialogs/' + dialogId + '?client=' + clientId,
    base + '/dialogs/' + dialogId + '?client=' + compact(clientId),
    base + '/dialogs/' + compact(dialogId) + '?client=' + clientId.toUpperCase(),
  ]) {
    assert.deepEqual(readRoute(path), { section: 'dialogs', serviceId, dialogId, clientId })
    assert.equal(
      returnPath(path),
      base + '/dialogs/' + compact(dialogId) + '?client=' + compact(clientId),
    )
  }
})

test('a direct workflow link without a service keeps its workflow across sign-in', () => {
  const canonical = '/app/workflows/' + compact(workflowId)
  for (const path of [canonical, '/app/workflows/' + workflowId.toUpperCase()]) {
    assert.deepEqual(readRoute(path), { section: 'scenarios', workflowId })
    assert.equal(returnPath(path), canonical)
  }
  for (const path of [
    '/app/workflows',
    '/app/workflows/',
    '/app/workflows/invalid',
    canonical + '/other',
    '/app/dialogs/' + dialogId,
    '/app/dialogs/' + compact(dialogId),
  ]) {
    assert.equal(readRoute(path), null, path)
    assert.equal(returnPath(path), null, path)
  }
})

test('non-canonical Base64 and malformed IDs are rejected in every ID position', () => {
  const valid = compact(workflowId)
  for (const bad of [
    valid.slice(1),
    valid + 'A',
    valid + '==',
    valid.slice(0, -1) + 'B', // nonzero padding bits, decodes to the same bytes
    '+' + valid.slice(1),
    '.' + valid.slice(1),
  ]) {
    for (const prefix of [
      '/app/',
      '/app/workflows/',
      base + '/workflows/',
      base + '/dialogs/',
      base + '/dialogs?client=',
    ]) {
      assert.equal(readRoute(prefix + bad), null, prefix + bad)
      assert.equal(returnPath(prefix + bad), null, prefix + bad)
    }
  }
})

test('old dashboard sections retain their meaning when entering Studio', () => {
  for (const [hash, section] of Object.entries({
    clients: 'audience',
    channels: 'settings',
    dialogs: 'dialogs',
    scenarios: 'scenarios',
  })) {
    assert.deepEqual(readRoute('/dashboard?ui=studio#' + hash), { section })
    assert.equal(returnPath('/dashboard?ui=legacy#' + hash), '/dashboard?ui=legacy#' + hash)
  }
})

test('invalid service, object or duplicate recipient filters never resolve to a different chat', () => {
  for (const path of [
    '/app/foo/dialogs',
    '/app//dialogs',
    base + '/dialogs/invalid',
    base + '/dialogs/' + dialogId + '/other',
    base + '/scenarios/fake',
    base + '/settings/foo',
    base + '/audience/foo',
    base + '/dialogs?client=',
    base + '/dialogs?client=' + clientId + '&client=' + clientId,
    base + '/dialogs?blocked=false',
  ]) {
    assert.equal(readRoute(path), null, path)
    assert.equal(returnPath(path), null, path)
  }
})
test('return after sign-in only keeps recognized local routes and parameters', () => {
  for (const path of [
    '//example.com',
    'https://example.com/app',
    '/login',
    '/app-extra',
    '/app/../login',
    '/dashboard/fake',
  ])
    assert.equal(returnPath(path), null, path)
  assert.equal(
    returnPath('/dashboard?ui=studio&return=https://example.com#clients'),
    '/dashboard?ui=studio#clients',
  )
  assert.equal(
    returnPath(base + '/dialogs/' + dialogId + '?search=private#text'),
    base + '/dialogs/' + compact(dialogId),
  )
  assert.equal(
    studioPath(serviceId, { section: 'dialogs', dialogId, text: 'private', search: 'a' }),
    base + '/dialogs/' + compact(dialogId),
  )
})
test('sign-in goes directly to Studio without visiting the legacy dashboard', () => {
  for (const target of [null, '/dashboard', '/app']) {
    assert.equal(postLoginPath(target, 'studio'), '/app')
  }
  assert.equal(postLoginPath('/app', null), '/app')
  assert.equal(postLoginPath(null, 'legacy'), '/dashboard')
  assert.equal(postLoginPath(null, null), '/dashboard')
})

test('a requested object or explicit interface takes priority after sign-in', () => {
  for (const version of [null, 'legacy', 'studio']) {
    assert.equal(
      postLoginPath('/app/' + serviceId + '/dialogs/' + dialogId + '?blocked=1', version),
      base + '/dialogs/' + compact(dialogId) + '?blocked=1',
    )
    assert.equal(
      postLoginPath('/app/workflows/' + workflowId, version),
      '/app/workflows/' + compact(workflowId),
    )
    assert.equal(
      postLoginPath('/dashboard?ui=legacy#clients', version),
      '/dashboard?ui=legacy#clients',
    )
    assert.equal(postLoginPath('/dashboard#scenarios', version), '/dashboard#scenarios')
  }
})

test('a broken dialog link still shows an error after login instead of selecting someone else', () => {
  const target = loginTargetFor(base + '/dialogs/bad-id?search=private')
  for (const version of [null, 'studio', 'legacy']) {
    const path = postLoginPath(target, version)
    assert.equal(path, '/app/invalid-link')
    assert.equal(readRoute(path), null)
  }
  assert.equal(loginTargetFor('https://example.com/app'), null)
})

test('a stale or untrusted stored destination cannot take over the redirect', () => {
  for (const target of ['//example.com', 'https://example.com/login', '/login', '/app/invalid']) {
    assert.equal(postLoginPath(target, 'studio'), '/app')
    assert.equal(postLoginPath(target, 'legacy'), '/dashboard')
  }
})
