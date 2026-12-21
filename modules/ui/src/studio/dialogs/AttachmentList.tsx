import { useEffect, useRef, useState } from 'react'
import { Icon } from '../Icon'
import { useLocale } from '../locale'
import type { Attachment } from './compose'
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
  failed,
}: {
  files: Attachment[]
  remove: (key: string) => void
  disabled: boolean
  failed?: string
}) {
  const { t, locale } = useLocale()
  const row = useRef<HTMLUListElement>(null)
  const last = files[files.length - 1]?.key
  useEffect(() => {
    const target = row.current
    if (!target) return
    if (failed) {
      target
        .querySelector('[data-failed=true]')
        ?.scrollIntoView({ block: 'nearest', inline: 'nearest' })
    } else {
      target.scrollLeft = target.scrollWidth
    }
  }, [last, failed])
  return (
    <ul className={s.list} aria-label={t('Вложения', 'Attachments')} ref={row}>
      {files.map((item) => {
        const { key, file, kind } = item
        const media = kind === 'photo' || kind === 'video'
        const kb = file.size / 1000
        const size = new Intl.NumberFormat(locale, {
          style: 'unit',
          unit: kb >= 1000 ? 'megabyte' : 'kilobyte',
          maximumFractionDigits: 1,
        }).format(kb >= 1000 ? kb / 1000 : kb)
        return (
          <li key={key} title={file.name} data-media={media} data-failed={key === failed}>
            <Thumbnail item={item} />
            {!media && (
              <span className={s.info}>
                <span dir="auto">{file.name}</span>
                <small>{size}</small>
              </span>
            )}
            <button
              type="button"
              disabled={disabled}
              title={t('Убрать файл', 'Remove file')}
              aria-label={t('Убрать файл', 'Remove file') + ' · ' + file.name}
              onClick={() => remove(key)}
            >
              <Icon name="x" size={14} />
            </button>
          </li>
        )
      })}
    </ul>
  )
}
