import type { FileDto, WorkflowBlockDto } from 's1-ui-api'
import { object, readJSON, translate, type Locale } from '../blocks/shared.ts'
import type { Variable } from '../cel/variables.ts'

export type AttachmentFields = { fileIds?: unknown; media?: unknown }
export type MessageFiles = AttachmentFields & { text?: unknown }

const uuid = /^[0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12}$/i
// send_message uses a read path in ref. Template expressions use a different syntax.
const readPath =
  /^(?:event\.text|(?:(?:input|state|dialog|args|local|config)\.[A-Za-z][A-Za-z0-9_]*|.+\.result)(?:\.(?:[A-Za-z][A-Za-z0-9_]*|[0-9]+))*)$/

export const fileId = (value: unknown): value is string =>
  typeof value === 'string' && uuid.test(value) && value !== '00000000-0000-0000-0000-000000000000'

export function serviceFile(file: FileDto, serviceId: string) {
  return file.serviceId === serviceId && !file.dialogId && fileId(file.id)
}

export function reference(value: unknown) {
  const row = object(value)
  return Object.keys(row).length === 1 && typeof row.ref === 'string' && readPath.test(row.ref)
    ? row.ref
    : ''
}

export function attachmentProblem({ media, text, fileIds }: MessageFiles, locale: Locale) {
  const t = translate(locale)
  if (media !== undefined) {
    if (fileIds !== undefined || text !== undefined)
      return t(
        'Медиаобъект отправляется отдельно, без подписи и других файлов.',
        'Send a media object without a caption or other files.',
      )
    if (!reference(media)) return t('Проверьте источник медиафайла.', 'Check the media source.')
  }
  if (
    fileIds !== undefined &&
    !reference(fileIds) &&
    !(
      Array.isArray(fileIds) &&
      fileIds.length &&
      fileIds.every((item) => fileId(item) || reference(item))
    )
  ) {
    return t('Проверьте вложения сообщения.', 'Check the message attachments.')
  }
  return ''
}

export type AttachmentSource = {
  ref: string
  name: string
  label: string
  kind: NonNullable<Variable['sourceKind']>
  list: boolean
  reply: boolean
}

// useVariables already restricts outputs to the paths leading to this message.
// Names and IDs alone are insufficient to recognise a file in arbitrary JSON.
export function attachmentSources(
  blocks: readonly WorkflowBlockDto[],
  variables: readonly Variable[],
  locale: Locale,
) {
  const t = translate(locale)
  const byId = new Map(blocks.map((b) => [b.id, b]))
  const result: AttachmentSource[] = []
  for (const { sourceId, rawReference: ref, group: name, sourceKind } of variables) {
    if (!sourceId || !ref) continue
    const source = byId.get(sourceId)
    if (!source) continue
    const type = source.type
    const reply = type === 'wait_message'
    if (!reply && type !== 'http' && type !== 'poll_http') continue
    const prefix = sourceId + '.result.'
    const list = ref === prefix + 'fileIds'
    if (!list && ref !== prefix + (reply ? 'files.0.id' : 'body.id')) continue
    let label = list
      ? reply
        ? t('Все вложения клиента', 'All files from the customer')
        : t('Все файлы из ответа', 'All response files')
      : reply
        ? t('Первое вложение клиента', 'First file from the customer')
        : t('Файл из ответа', 'Response file')
    if (!reply && !list && type === 'http') {
      const kind = object(object(readJSON(source.metadata)).response).kind
      if (kind === 'video') label = t('Видео из ответа', 'Response video')
      else if (kind === 'photo') label = t('Фото из ответа', 'Response photo')
      else if (kind === 'audio') label = t('Аудио из ответа', 'Response audio')
      else if (kind === 'document') label = t('Документ из ответа', 'Response document')
    }
    result.push({
      ref,
      name,
      label,
      list,
      reply,
      kind: sourceKind ?? (reply ? 'question' : 'request'),
    })
  }
  return result
}

// A reference to a list occupies the entire fileIds field. It cannot be
// nested inside a list of individual IDs or appended to another attachment.
export function attach<T extends AttachmentFields>(value: T, source: AttachmentSource | string): T {
  if (value.media !== undefined || (value.fileIds !== undefined && !Array.isArray(value.fileIds)))
    return value
  const ids = value.fileIds ?? []
  if (typeof source === 'string') {
    if (!fileId(source) || ids.includes(source)) return value
    return { ...value, fileIds: [...ids, source] }
  }
  const item = { ref: source.ref }
  if (!reference(item)) return value
  if (source.list) return ids.length ? value : { ...value, fileIds: item }
  if (ids.some((id) => reference(id) === source.ref)) return value
  return { ...value, fileIds: [...ids, item] }
}

export function detach<T extends AttachmentFields>(value: T, index: number): T {
  const next = { ...value }
  if (next.media !== undefined) delete next.media
  else if (Array.isArray(next.fileIds) && next.fileIds.length > 1) {
    next.fileIds = next.fileIds.filter((_, position) => position !== index)
  } else delete next.fileIds
  return next
}

export function moveAttachment<T extends AttachmentFields>(
  value: T,
  index: number,
  offset: -1 | 1,
): T {
  if (!Array.isArray(value.fileIds)) return value
  const ids = [...value.fileIds]
  const target = index + offset
  if (index < 0 || index >= ids.length || target < 0 || target >= ids.length) return value
  ids.splice(target, 0, ...ids.splice(index, 1))
  return { ...value, fileIds: ids }
}
