import test from 'node:test'
import assert from 'node:assert/strict'
import {
  attachmentFor,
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
    const result = await prepareFiles(recipient, [photo()], async () => ({
      ...upload('a'),
      ...patch,
    }))
    assert.equal(result.ok, false)
    assert.equal(result.files[0].id, undefined)
  }
})
