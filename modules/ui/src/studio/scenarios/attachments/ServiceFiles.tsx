import { useEffect, useLayoutEffect, useRef, useState } from 'react'
import { useInfiniteQuery, useQuery, useQueryClient } from '@tanstack/react-query'
import { Check, FileText, Film, Image, Music, Plus, Upload } from 'lucide-react'
import { Configuration, ResponseError, ServiceFileApi, type FileDto } from 's1-ui-api'
import { fetchReportingUnauthorized } from '@/lib/session'
import { useLocale } from '@/studio/locale'
import { nextPage } from '../../api'
import { attachmentFor } from '../../dialogs/compose'
import { fileContentUrl, filesApi } from '../../messages/files'
import editor from '../Editor.module.css'
import { serviceFile } from './model'
import s from './Attachments.module.css'

const library = new ServiceFileApi(
  new Configuration({ basePath: '', fetchApi: fetchReportingUnauthorized }),
)
const fileKey = (serviceId: string, id: string) => ['studio', 'service-file', serviceId, id]
const listKey = (serviceId: string) => ['studio', 'service-files', serviceId]

function FileInfo({ file }: { file: FileDto }) {
  const { locale, t } = useLocale()
  const [src, setSrc] = useState('')
  const { id, serviceId, kind, mimeType, size } = file
  const title = {
    document: t('Документ', 'Document'),
    photo: t('Фото', 'Photo'),
    video: t('Видео', 'Video'),
    audio: t('Аудио', 'Audio'),
  }[kind]
  const Icon = { document: FileText, photo: Image, video: Film, audio: Music }[kind] ?? FileText
  const exponent = Math.max(0, Math.min(3, Math.floor(Math.log10(Math.max(1, size)) / 3)))
  const bytes = new Intl.NumberFormat(locale, {
    style: 'unit',
    unit: ['byte', 'kilobyte', 'megabyte', 'gigabyte'][exponent],
    maximumFractionDigits: 1,
  }).format(size / 1000 ** exponent)
  // The file content endpoint streams the full file, not a thumbnail.
  useEffect(() => {
    if (
      kind !== 'photo' ||
      size > 2 * 1024 * 1024 ||
      !/^image\/(png|jpeg|gif|webp)$/i.test(mimeType)
    )
      return
    let current = true
    void fileContentUrl(serviceId, id).then(
      (url) => {
        if (current) setSrc(url)
      },
      () => {},
    )
    return () => {
      current = false
    }
  }, [kind, size, mimeType, id, serviceId])
  return (
    <>
      <span className={s.icon} aria-hidden>
        {src ? (
          <img src={src} alt="" loading="lazy" onError={() => setSrc('')} />
        ) : (
          <Icon size={17} />
        )}
      </span>
      <span className={s.name}>
        <span>{file.name || title}</span>
        <small>
          {file.name ? title : mimeType} · {bytes}
        </small>
      </span>
    </>
  )
}

export function SelectedFile({ serviceId, id }: { serviceId: string; id: string }) {
  const { t } = useLocale()
  const query = useQuery({
    queryKey: fileKey(serviceId, id),
    enabled: Boolean(serviceId),
    staleTime: 60_000,
    retry: false,
    queryFn: async ({ signal }) => {
      const file = await filesApi.getFile({ serviceId, id }, { signal })
      return file.id === id && serviceFile(file, serviceId) ? file : null
    },
  })
  if (query.data) return <FileInfo file={query.data} />
  return (
    <span className={s.name}>
      <span>
        {query.isLoading
          ? t('Загружаем файл…', 'Loading file…')
          : t('Файл недоступен', 'File unavailable')}
      </span>
      {!query.isLoading && (
        <small>
          {query.isError &&
          (!(query.error instanceof ResponseError) || query.error.response.status !== 404)
            ? t('Не удалось загрузить данные файла.', 'Could not load file details.')
            : t(
                'Проверьте вложение перед публикацией.',
                'Check this attachment before publishing.',
              )}
        </small>
      )}
    </span>
  )
}

type Props = {
  serviceId: string
  selected: unknown[]
  busy: boolean
  onBusy: (busy: boolean) => void
  onPick: (id: string) => void
}

export function ServiceFiles({ serviceId, selected, busy, onBusy, onPick }: Props) {
  const { t } = useLocale()
  const client = useQueryClient()
  const query = useInfiniteQuery({
    queryKey: listKey(serviceId),
    initialPageParam: 0,
    enabled: Boolean(serviceId),
    queryFn: ({ pageParam, signal }) =>
      library.listServiceFiles({ serviceId, page: pageParam, size: 20 }, { signal }),
    getNextPageParam: nextPage,
    retry: false,
  })
  const rows = new Map<string, FileDto>()
  for (const page of query.data?.pages ?? []) {
    for (const file of page.items) if (serviceFile(file, serviceId)) rows.set(file.id, file)
  }

  const input = useRef<HTMLInputElement>(null)
  const upload = useRef<AbortController | null>(null)
  const [error, setError] = useState('')
  // The author may keep editing the caption during an upload.
  const handlers = useRef({ onBusy, onPick })
  useLayoutEffect(() => {
    handlers.current = { onBusy, onPick }
  }, [onBusy, onPick])
  useLayoutEffect(
    () => () => {
      if (upload.current) {
        upload.current.abort()
        handlers.current.onBusy(false)
      }
    },
    [serviceId],
  )

  function select(file: FileDto) {
    client.setQueryData(fileKey(serviceId, file.id), file)
    handlers.current.onPick(file.id)
  }
  async function add(file: File) {
    if (upload.current || !serviceId) return
    if (!file.size)
      return setError(
        t('Этот файл пуст. Выберите другой.', 'This file is empty. Choose another one.'),
      )
    const pending = new AbortController()
    upload.current = pending
    onBusy(true)
    setError('')
    try {
      const result = await library.uploadServiceFile(
        {
          serviceId,
          name: file.name,
          kind: attachmentFor(file, true).kind,
          mimeType: file.type || 'application/octet-stream',
          body: file,
        },
        { signal: pending.signal },
      )
      if (pending.signal.aborted) return
      if (!serviceFile(result, serviceId)) throw new Error('Invalid service file')
      void client.invalidateQueries({ queryKey: listKey(serviceId) })
      select(result)
    } catch (cause) {
      if (pending.signal.aborted) return
      if (cause instanceof ResponseError && cause.response.status === 413) {
        setError(
          t(
            'Файл слишком большой. Выберите другой.',
            'This file is too large. Choose another one.',
          ),
        )
      } else if (cause instanceof ResponseError && cause.response.status === 400) {
        setError(
          t(
            'Не удалось добавить файл. Проверьте формат.',
            'Could not add the file. Check its format.',
          ),
        )
      } else {
        setError(t('Не удалось загрузить файл. Попробуйте ещё раз.', 'Upload failed. Try again.'))
      }
    } finally {
      if (!pending.signal.aborted) {
        upload.current = null
        handlers.current.onBusy(false)
      }
    }
  }
  return (
    <>
      <input
        type="file"
        hidden
        ref={input}
        onChange={(e) => {
          const file = e.currentTarget.files?.[0]
          e.currentTarget.value = ''
          if (file) void add(file)
        }}
      />
      <button
        type="button"
        className={editor.secondary}
        onClick={() => input.current?.click()}
        disabled={busy || !serviceId}
      >
        <Upload size={15} />
        {busy
          ? t('Загружаем…', 'Uploading…')
          : t('Загрузить в файлы сервиса', 'Upload to service files')}
      </button>
      {error && (
        <p role="alert" className={s.error}>
          {error}
        </p>
      )}
      {query.isLoading && <p role="status">{t('Загружаем файлы…', 'Loading files…')}</p>}
      {query.isSuccess && !rows.size && (
        <p>{t('Пока нет общих файлов.', 'No shared files yet.')}</p>
      )}
      {!!rows.size && (
        <div className={s.results}>
          {[...rows.values()].map((file) => {
            const chosen = selected.includes(file.id)
            return (
              <button
                type="button"
                key={file.id}
                className={s.item}
                disabled={busy || chosen}
                aria-pressed={chosen}
                onClick={() => select(file)}
              >
                <FileInfo file={file} />
                {chosen ? <Check size={15} /> : <Plus size={15} />}
              </button>
            )
          })}
        </div>
      )}
      {query.isError && (
        <p role="alert" className={s.error}>
          {t('Не удалось получить файлы сервиса.', 'Could not load service files.')}
        </p>
      )}
      {query.hasNextPage || query.isError ? (
        <button
          type="button"
          disabled={query.isFetching || busy}
          className={editor.secondary}
          onClick={() => (query.hasNextPage ? void query.fetchNextPage() : void query.refetch())}
        >
          {query.isError ? t('Повторить', 'Retry') : t('Показать ещё', 'Show more')}
        </button>
      ) : null}
    </>
  )
}
