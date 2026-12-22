import { useQuery } from '@tanstack/react-query'
import { useEffect, useRef, useState, type ReactNode, type CSSProperties } from 'react'
import { useLocale } from '@/studio/locale'
import { Skeleton } from '../Skeleton'
import { Icon } from '../Icon'
import { labels } from './copy'
import { fileContentUrl, filesApi } from './files'
import styles from './MessageTimeline.module.css'

interface MessageFileProps {
  id: string
  serviceId: string
  dialogId: string
}

// s1-files may stream the entire file even for a metadata request.
// Larger videos wait for explicit playback. Files outside the viewport are lazy.
const videoPreviewLimit = 8 * 1024 * 1024

function sizeLabel(bytes: number, locale: string) {
  const units = ['byte', 'kilobyte', 'megabyte', 'gigabyte']
  const exponent = Math.min(units.length - 1, Math.floor(Math.log10(Math.max(bytes, 1)) / 3))
  return new Intl.NumberFormat(locale, {
    style: 'unit',
    unit: units[exponent],
    maximumFractionDigits: 1,
  }).format(bytes / 1000 ** exponent)
}

export function MessageFile({ id, serviceId, dialogId }: MessageFileProps) {
  const { locale, t } = useLocale()
  const container = useRef<HTMLDivElement>(null)
  const [nearby, setNearby] = useState(false)
  const [previewFailed, setPreviewFailed] = useState(false)
  const [expanded, setExpanded] = useState(false)
  const [dimensions, setDimensions] = useState<CSSProperties>()
  const [playRequested, setPlayRequested] = useState(false)

  function measure(width: number, height: number) {
    if (!width || !height) return
    setDimensions({ '--ratio': width / height, '--source-width': width + 'px' } as CSSProperties)
  }

  useEffect(() => {
    if (!container.current || typeof IntersectionObserver === 'undefined') {
      setNearby(true)
      return
    }
    const observer = new IntersectionObserver(
      ([entry]) => {
        if (entry.isIntersecting) {
          setNearby(true)
          observer.disconnect()
        }
      },
      { rootMargin: '250px' },
    )
    observer.observe(container.current)
    return () => observer.disconnect()
  }, [])

  const file = useQuery({
    queryKey: ['studio', 'message-file', serviceId, dialogId, id],
    enabled: Boolean(serviceId && nearby),
    retry: false,
    staleTime: 60_000,
    queryFn: async ({ signal }) => {
      const metadata = await filesApi.getFile({ id, serviceId }, { signal })
      if (
        metadata.id !== id ||
        metadata.serviceId !== serviceId ||
        (metadata.dialogId && metadata.dialogId !== dialogId)
      )
        return null
      return { ...metadata, src: await fileContentUrl(serviceId, id) }
    },
  })

  if (!serviceId || file.isError || file.data === null) {
    return (
      <div className={styles.fileStatus} role="status">
        {t(...labels.fileError)}
        {serviceId && file.isError && (
          <button type="button" onClick={() => void file.refetch()}>
            {t(...labels.retry)}
          </button>
        )}
      </div>
    )
  }

  if (!file.data) {
    return (
      <div
        ref={container}
        className={styles.fileStatus}
        role="status"
        aria-label={t(...labels.loadingFile)}
      >
        <Skeleton width={32} height={32} radius={8} />
        <Skeleton width={112} height={13} />
      </div>
    )
  }

  const { kind, name, src, size, mimeType } = file.data
  const caption: readonly [string, string] = labels[kind] ?? labels.document
  const title = name?.trim() || t(...caption)
  const sizeText = sizeLabel(size, locale)
  const downloadLabel = [t(...labels.download), title, sizeText].join(' · ')
  const media = {
    src,
    'aria-label': title,
    onError: () => setPreviewFailed(true),
  }
  const download = (
    <a
      className={styles.download}
      href={src}
      download={name || true}
      title={downloadLabel}
      aria-label={downloadLabel}
    >
      <Icon name="up" size={16} />
    </a>
  )

  if (!previewFailed && kind === 'photo' && mimeType.startsWith('image/')) {
    return (
      <div className={styles.photo} style={dimensions}>
        <button
          type="button"
          className={styles.openPhoto}
          title={t(...labels.openPhoto)}
          aria-label={t(...labels.openPhoto) + ' · ' + title}
          onClick={() => setExpanded(true)}
        >
          <img
            {...media}
            loading="lazy"
            alt={title}
            onLoad={({ currentTarget: image }) => measure(image.naturalWidth, image.naturalHeight)}
          />
        </button>
        {download}
        {expanded && (
          <PhotoViewer src={src} alt={title} onClose={() => setExpanded(false)}>
            {download}
          </PhotoViewer>
        )}
      </div>
    )
  }

  if (!previewFailed && kind === 'video' && mimeType.startsWith('video/')) {
    if (size > videoPreviewLimit && !playRequested) {
      const play = t(...labels.playVideo)
      return (
        <div className={styles.videoPending}>
          <button
            type="button"
            title={play}
            aria-label={play + ' · ' + sizeText}
            onClick={() => setPlayRequested(true)}
          >
            <Icon name="play" size={18} />
            {t(...labels.video)}
            <small>{sizeText}</small>
          </button>
          {download}
        </div>
      )
    }
    return (
      <div className={styles.video} style={dimensions}>
        <video
          {...media}
          playsInline
          controls
          autoPlay={playRequested}
          preload="metadata"
          onLoadedMetadata={({ currentTarget: video }) =>
            measure(video.videoWidth, video.videoHeight)
          }
        />
        {download}
      </div>
    )
  }

  return (
    <div className={styles.file}>
      {previewFailed && (
        <div role="status" className={styles.fileStatus}>
          {t(...labels.previewError)}
          <button type="button" onClick={() => setPreviewFailed(false)}>
            {t(...labels.retry)}
          </button>
        </div>
      )}
      {!previewFailed && kind === 'audio' && mimeType.startsWith('audio/') && (
        <audio {...media} controls preload="none" />
      )}
      <a href={src} download={name || true} title={downloadLabel} aria-label={downloadLabel}>
        <Icon name="file" size={19} />
        <span>
          <span dir="auto">{title}</span>
          <small>{sizeText}</small>
        </span>
        <Icon name="up" size={16} />
      </a>
    </div>
  )
}

// The content endpoint always returns an attachment. Opening the URL in a new
// tab downloads it, so display the image in the browser's modal top layer.
function PhotoViewer({
  src,
  alt,
  children,
  onClose,
}: {
  src: string
  alt: string
  children: ReactNode
  onClose: () => void
}) {
  const { t } = useLocale()
  const dialog = useRef<HTMLDialogElement>(null)
  const close = t(...labels.close)
  useEffect(() => {
    dialog.current?.showModal()
  }, [])
  return (
    <dialog
      ref={dialog}
      className={styles.viewer}
      aria-label={alt}
      onClose={onClose}
      onKeyDown={(event) => event.stopPropagation()}
      onClick={(event) => {
        if (event.target === event.currentTarget) event.currentTarget.close()
      }}
    >
      <img src={src} alt={alt} />
      <div>
        {children}
        <button
          type="button"
          title={close}
          aria-label={close}
          onClick={() => dialog.current?.close()}
        >
          <Icon name="x" />
        </button>
      </div>
    </dialog>
  )
}
