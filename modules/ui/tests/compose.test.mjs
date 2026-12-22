import test from 'node:test'
import assert from 'node:assert/strict'
import {
  attachmentFor,
  attachmentStatus,
  draftKey,
  messageRequest,
  prepareFiles,
} from '../src/studio/dialogs/compose.ts'

const recipient = { serviceId: 'service', dialogId: 'dialog', clientId: 'client' }
const upload = (id) => ({ ...recipient, id })
const photo = () => attachmentFor(new File(['x'], 'photo.jpg', { type: 'image/jpeg' }), true)

test('reply and incoming drafts are scoped to the same recipient but never share a key', () => {
  const key = draftKey(recipient, 'outbound')
  assert.notEqual(key, draftKey(recipient, 'inbound'))
  for (const field of Object.keys(recipient))
    assert.notEqual(key, draftKey({ ...recipient, [field]: 'other' }, 'outbound'))
})

test('only incoming messages identify the author and whitespace-only captions are omitted', () => {
  assert.deepEqual(messageRequest(recipient, 'inbound', ' hello ', []), {
    direction: 'inbound',
    clientId: 'client',
    dialogId: 'dialog',
    text: 'hello',
  })
  assert.deepEqual(messageRequest(recipient, 'outbound', '  ', ['a', 'b']), {
    direction: 'outbound',
    dialogId: 'dialog',
    fileIds: ['a', 'b'],
  })
})

test('multiple attachments are distinct and the file picker can send an uncompressed document', () => {
  const a = photo()
  assert.equal(a.kind, 'photo')
  assert.notEqual(a.key, photo().key)
  assert.equal(attachmentFor(a.file, false).kind, 'document')
  assert.equal(
    attachmentFor(new File(['x'], 'clip.mp4', { type: 'video/mp4' }), true).kind,
    'video',
  )
})

test('retry skips earlier uploads and preserves the order of all files', async () => {
  const files = [photo(), photo(), photo()]
  const first = await prepareFiles(recipient, files, async (_, i) => {
    if (i === 1) throw new Error('Interrupted')
    return upload('first')
  })
  assert.equal(first.ok, false)
  assert.equal(first.failed.key, files[1].key)
  assert.equal(first.files[0].id, 'first')
  assert.equal(files[0].id, undefined)
  const sent = []
  const retry = await prepareFiles(recipient, first.files, async (_, i) => {
    sent.push(i)
    return upload(String(i))
  })
  assert.deepEqual(sent, [1, 2])
  assert.deepEqual(retry.ids, ['first', '1', '2'])
})

test('uploads returned for another service or conversation cannot be sent', async () => {
  for (const patch of [{ serviceId: 'other' }, { dialogId: 'other' }, { id: '' }]) {
    const progress = []
    const result = await prepareFiles(
      recipient,
      [photo()],
      async () => ({ ...upload('a'), ...patch }),
      (items) => progress.push(items),
    )
    assert.equal(progress.length, 0)
    assert.equal(result.ok, false)
    assert.equal(result.files[0].id, undefined)
  }
})

test('attachments report progress only after a confirmed upload, including retries', async () => {
  const files = [photo(), photo(), photo()]
  const statuses = (items, active, failed) =>
    items.map((item) => attachmentStatus(item, active?.key, failed?.key))
  assert.deepEqual(statuses(files), ['attached', 'attached', 'attached'])
  assert.deepEqual(statuses(files, files[0]), ['uploading', 'queued', 'queued'])
  const progress = []
  const track = (items) => progress.push(items)
  const first = await prepareFiles(
    recipient,
    files,
    async (_, index) => {
      if (index === 1) throw new Error('Interrupted')
      return upload(String(index))
    },
    track,
  )
  assert.equal(progress.length, 1)
  assert.deepEqual(statuses(progress[0], files[1]), ['uploaded', 'uploading', 'queued'])
  assert.deepEqual(statuses(first.files, null, first.failed), ['uploaded', 'failed', 'attached'])

  const retry = await prepareFiles(recipient, first.files, async (_, i) => upload(String(i)), track)
  assert.deepEqual(retry.ids, ['0', '1', '2'])
  assert.equal(progress.length, 3)
  assert.deepEqual(statuses(progress[1], files[2]), ['uploaded', 'uploaded', 'uploading'])
  assert.deepEqual(statuses(progress[2]), ['uploaded', 'uploaded', 'uploaded'])
})
