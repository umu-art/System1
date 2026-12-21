import assert from 'node:assert/strict'
import test from 'node:test'
import { replaceAccount, matchesBlockResult } from '../src/studio/clientState.ts'
import { matchesDialog, replyRestriction, selectedDialog } from '../src/studio/dialogs/model.ts'

const dialog = { id: 'd', type: 'private', serviceId: 's', clientIds: ['c'] }
const client = { clientId: 'c', serviceId: 's' }

test('filtering out the selected dialog leaves no reply target', () => {
  assert.equal(selectedDialog([{ id: 'other' }], dialog.id), undefined)
  assert.equal(selectedDialog([{ id: 'other' }, dialog], dialog.id), dialog)
})

test('reply requires one matching account in this service, without restrictions', () => {
  assert.equal(replyRestriction(dialog, client), undefined)
  for (const changes of [
    { clientId: 'other' },
    { serviceId: 'other' },
    { restricted: true },
    { blocked: true },
  ]) {
    assert.ok(replyRestriction(dialog, { ...client, ...changes }))
  }
  for (const changes of [
    { clientIds: ['c', 'b'] },
    { type: 'group' },
    { status: 'client_blocked_bot' },
  ]) {
    assert.ok(replyRestriction({ ...dialog, ...changes }, client))
  }
  assert.ok(replyRestriction(dialog))
})

test('the dialog loaded outside the current page must also match the workspace and filters', () => {
  const { serviceId, clientIds: [clientId] } = dialog
  const row = { ...dialog, status: 'active' }
  assert.ok(matchesDialog(row, serviceId))
  assert.ok(matchesDialog(row, serviceId, clientId))
  assert.equal(matchesDialog(row, 'another'), false)
  assert.equal(matchesDialog(row, serviceId, 'another'), false)
  assert.equal(matchesDialog(row, serviceId, clientId, 'client_blocked_bot'), false)
})

test('blocking changes only the matching account in this service and preserves the original page', () => {
  const other = { ...client, serviceId: 'another' }
  const updated = { ...client, blocked: true }
  const page = { items: [other, client], total: 2 }
  assert.equal(matchesBlockResult(client, updated, true), true)
  assert.equal(matchesBlockResult(client, updated, false), false)
  assert.equal(matchesBlockResult(other, updated, true), false)
  assert.deepEqual(replaceAccount(page, updated), { items: [other, updated], total: 2 })
  assert.equal(page.items[1], client)
})

test('unblocking an account cannot lift a bot block or a separate server restriction', () => {
  assert.equal(replyRestriction(dialog, { ...client, blocked: true }), 'blocked')
  const unblocked = { ...client, blocked: false }
  assert.equal(replyRestriction(dialog, unblocked), undefined)
  assert.equal(replyRestriction({ ...dialog, status: 'client_blocked_bot' }, unblocked), 'bot')
  assert.equal(replyRestriction(dialog, { ...unblocked, restricted: true }), 'restricted')
})
