import type { CreateMessageRequest, FileDto, FileKind, MessageDirection } from 's1-ui-api'

export type Attachment = {
  key: string
  file: File
  kind: FileKind
  id?: string
}

export type Recipient = { serviceId: string; dialogId: string; clientId: string }

export function attachmentStatus(item: Attachment, uploading?: string, failed?: string) {
  if (item.id) return 'uploaded'
  if (item.key === failed) return 'failed'
  if (!uploading) return 'attached'
  return item.key === uploading ? 'uploading' : 'queued'
}

export function draftKey(
  { serviceId, dialogId, clientId }: Recipient,
  direction: MessageDirection,
) {
  return [serviceId, dialogId, clientId, direction].join('/')
}

export function attachmentFor(file: File, media: boolean): Attachment {
  let kind: FileKind = 'document'
  if (file.type.startsWith('audio/')) kind = 'audio'
  if (media && file.type.startsWith('video/')) kind = 'video'
  if (media && file.type.startsWith('image/')) kind = 'photo'
  return { key: crypto.randomUUID(), file, kind }
}

export function messageRequest(
  recipient: Recipient,
  direction: MessageDirection,
  text: string,
  fileIds: string[],
): CreateMessageRequest {
  return {
    dialogId: recipient.dialogId,
    direction,
    ...(direction === 'inbound' && { clientId: recipient.clientId }),
    ...(text.trim() && { text: text.trim() }),
    ...(fileIds.length && { fileIds }),
  }
}

// A retry must keep both the order and the IDs of successful uploads.
export async function prepareFiles(
  { serviceId, dialogId }: Recipient,
  files: Attachment[],
  upload: (
    attachment: Attachment,
    index: number,
  ) => Promise<Pick<FileDto, 'id' | 'serviceId' | 'dialogId'>>,
  onUploaded?: (files: Attachment[]) => void,
) {
  const prepared = files.slice()
  const ids: string[] = []
  for (const [index, item] of files.entries()) {
    if (item.id) {
      ids.push(item.id)
      continue
    }
    try {
      const saved = await upload(item, index)
      if (!saved.id || saved.serviceId !== serviceId || saved.dialogId !== dialogId)
        throw new Error('Unexpected upload destination')
      prepared[index] = { ...item, id: saved.id }
      ids.push(saved.id)
    } catch (cause) {
      return { ok: false as const, files: prepared, failed: item, cause }
    }
    onUploaded?.(prepared.slice())
  }
  return { ok: true as const, files: prepared, ids }
}
