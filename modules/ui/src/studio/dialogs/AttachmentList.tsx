import { useEffect, useRef, useState } from 'react'
import { Icon } from '../Icon'
import { useLocale } from '../locale'
import { attachmentStatus, type Attachment } from './compose'
import s from './AttachmentList.module.css'

function Thumbnail({ item }: { item: Attachment }) {
  const [src, setSrc] = useState<string>()
  const [failed, setFailed] = useState(false)
  const { file, kind } = item
  useEffect(() => {
    if (kind !== 'photo' && kind !== 'video') return
    const url = URL.createObjectURL(file)
    setSrc(url)
    return () => URL.revokeObjectURL(url)
  }, [file, kind])
  if (!src || failed) return <Icon name="file" size={21} />
  if (kind === 'video')
    return (
      <>
        <video src={src} muted playsInline preload="metadata" onError={() => setFailed(true)} />
        <span className={s.play}>
          <Icon name="play" size={14} />
        </span>
      </>
    )
  return <img src={src} alt="" onError={() => setFailed(true)} />
}

export function AttachmentList({
  files,
  remove,
  disabled,
  uploading,
  failed,
}: {
  files: Attachment[]
  remove: (key: string) => void
  disabled: boolean
  uploading?: string
  failed?: string
}) {
  const { t, locale } = useLocale()
  const row = useRef<HTMLUListElement>(null)
  const last = files[files.length - 1]?.key
  const labels = {
    attached: t('Прикреплён', 'Attached'),
    queued: t('В очереди', 'Queued'),
    uploading: t('Загрузка…', 'Uploading…'),
    uploaded: t('Загружен', 'Uploaded'),
    failed: t('Ошибка загрузки', 'Upload failed'),
  }
  useEffect(() => {
    const target = row.current
    if (!target) return
    if (failed || uploading) {
      target
        .querySelector('[data-state="failed"], [data-state="uploading"]')
        ?.scrollIntoView({ block: 'nearest', inline: 'nearest' })
    } else if (!disabled) {
      target.scrollLeft = target.scrollWidth
    }
  }, [last, failed, uploading, disabled])
  return (
    <ul className={s.list} aria-label={t('Вложения', 'Attachments')} ref={row}>
      {files.map((item) => {
        const { key, file } = item
        const status = attachmentStatus(item, uploading, failed)
        const kb = file.size / 1000
        const size = new Intl.NumberFormat(locale, {
          style: 'unit',
          unit: kb >= 1000 ? 'megabyte' : 'kilobyte',
          maximumFractionDigits: 1,
        }).format(kb >= 1000 ? kb / 1000 : kb)
        const description =
          status === 'attached'
            ? t('Загрузится при отправке', 'Upload starts when you send')
            : labels[status]
        return (
          <li key={key} title={`${file.name} · ${size} · ${description}`} data-state={status}>
            <span className={s.thumbnail} aria-hidden="true">
              <Thumbnail item={item} />
            </span>
            <span className={s.info}>
              <span dir="auto">{file.name}</span>
              <small>
                {status === 'queued' && <Icon name="clock" size={13} />}
                {status === 'uploading' && <span className={s.spinner} aria-hidden="true" />}
                {status === 'uploaded' && <Icon name="check" size={14} />}
                {labels[status]}
              </small>
            </span>
            {!disabled && (
              <button
                type="button"
                title={t('Убрать файл', 'Remove file')}
                aria-label={t('Убрать файл', 'Remove file') + ' · ' + file.name}
                onClick={() => remove(key)}
              >
                <Icon name="x" size={14} />
              </button>
            )}
          </li>
        )
      })}
    </ul>
  )
}
