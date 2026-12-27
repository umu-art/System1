import { useId, useRef, useState } from 'react'
import { Check, Paperclip, Plus, X } from 'lucide-react'
import type { WorkflowBlockDto } from 's1-ui-api'
import { useLocale } from '@/studio/locale'
import { BlockIcon } from '../BlockIcon'
import { Controls } from '../blocks/fields'
import { useVariables } from '../cel/VariablePicker'
import editor from '../Editor.module.css'
import { SelectedFile, ServiceFiles } from './ServiceFiles'
import {
  attach,
  detach,
  fileId,
  reference,
  moveAttachment,
  attachmentSources,
  type MessageFiles,
  type AttachmentSource,
} from './model'
import s from './Attachments.module.css'

type Scope = { blocks: WorkflowBlockDto[]; blockId: string }
type Props<T> = Scope & {
  serviceId: string
  value: T
  onChange?: (next: T) => void
  onBusyChange?: (busy: boolean) => void
}

function SourceName({ source }: { source: AttachmentSource }) {
  return (
    <>
      <BlockIcon kind={source.kind} size={27} />
      <span className={s.name}>
        <span>{source.label}</span>
        <small>{source.name}</small>
      </span>
    </>
  )
}

const emptyScope: Scope = { blocks: [], blockId: '' }

export function Attachments<T extends MessageFiles>(props: Props<T>) {
  const { serviceId, value, onChange, onBusyChange } = props
  const { locale, t } = useLocale()
  const [open, setOpen] = useState(false)
  const [busy, setBusy] = useState(false)
  const [fromBlocks, setFromBlocks] = useState(false)
  const button = useRef<HTMLButtonElement>(null)
  const panel = useId()
  const media = value.media !== undefined
  const ids = value.fileIds
  const list = ids !== undefined && !Array.isArray(ids)
  const selected: unknown[] = media ? [value.media] : list ? [ids] : Array.isArray(ids) ? ids : []
  // The projection is only needed to name block outputs. Plain text messages
  // should not project every workflow block on each keystroke.
  const needsSources = media || list || open || selected.some((item) => typeof item !== 'string')
  const variables = useVariables(needsSources ? props : emptyScope)
  const sources = needsSources ? attachmentSources(props.blocks, variables, locale) : []
  const singleMedia =
    media && sources.find((source) => !source.list && source.ref === reference(value.media) + '.id')

  function choose(source: AttachmentSource | string) {
    onChange?.(attach(value, source))
    close()
  }
  function close() {
    setOpen(false)
    button.current?.focus()
  }
  const rows = selected.map((item, index) => {
    const path = reference(item)
    const source =
      singleMedia || sources.find((source) => source.ref === path && source.list === list)
    return (
      <div className={s.row} key={index}>
        {fileId(item) ? (
          <SelectedFile key={item} serviceId={serviceId} id={item} />
        ) : source ? (
          <SourceName source={source} />
        ) : (
          <span className={s.name}>
            <span>
              {list
                ? t('Файлы из переменной', 'Files from variable')
                : t('Файл из переменной', 'File from variable')}
            </span>
            <small>{path || t('Проверьте ссылку', 'Check reference')}</small>
          </span>
        )}
        {onChange && !busy && (
          <Controls
            label={t('Вложение', 'Attachment') + ' ' + (index + 1)}
            up={index > 0 ? () => onChange(moveAttachment(value, index, -1)) : undefined}
            down={
              index < selected.length - 1
                ? () => onChange(moveAttachment(value, index, 1))
                : undefined
            }
            remove={() => onChange(detach(value, index))}
          />
        )}
      </div>
    )
  })
  if (!onChange) return <div className={s.root}>{rows}</div>
  return (
    <div className={s.root}>
      {rows}
      {list && (
        <p>
          {value.text
            ? t(
                'Список отправится целиком. Если файлов нет, клиент получит только текст.',
                'The whole list is sent together. If empty, the customer receives just the text.',
              )
            : t(
                'Если список пуст, сообщение без текста не отправится.',
                'Without a caption, an empty list cannot be sent.',
              )}
        </p>
      )}
      {sources.some(
        (source) =>
          source.reply && !source.list && selected.some((item) => reference(item) === source.ref),
      ) && (
        <p>
          {t(
            'Если клиент не прикрепит файл, сообщение не отправится.',
            'The message cannot be sent if the customer replies without a file.',
          )}
        </p>
      )}
      {media &&
        (singleMedia && ids === undefined ? (
          <button
            className={editor.secondary}
            type="button"
            onClick={() => onChange(attach(detach(value, 0), singleMedia))}
          >
            {t('Добавить подпись или другие файлы', 'Add a caption or more files')}
          </button>
        ) : (
          <p>
            {t(
              'Этот файл отправляется без подписи и других вложений.',
              'This file is sent without a caption or other attachments.',
            )}
          </p>
        ))}
      {!media && !list && (
        <button
          ref={button}
          type="button"
          className={editor.secondary}
          disabled={busy}
          aria-expanded={open}
          aria-controls={open ? panel : undefined}
          onClick={() => setOpen(!open)}
        >
          <Paperclip size={15} />
          {selected.length
            ? t('Добавить ещё файл', 'Add another file')
            : t('Прикрепить файл', 'Attach file')}
        </button>
      )}
      {open && !media && !list && (
        <div
          id={panel}
          className={s.panel}
          onKeyDown={(event) => {
            if (event.key === 'Escape') {
              event.stopPropagation()
              if (!busy) close()
            }
          }}
        >
          <div className={s.head}>
            <div className={s.switches}>
              <button
                type="button"
                aria-pressed={!fromBlocks}
                disabled={busy}
                onClick={() => setFromBlocks(false)}
              >
                {t('Файлы сервиса', 'Service files')}
              </button>
              <button
                type="button"
                aria-pressed={fromBlocks}
                disabled={busy}
                onClick={() => setFromBlocks(true)}
              >
                {t('Из сценария', 'From workflow')}
              </button>
            </div>
            <button
              type="button"
              className={editor.icon}
              aria-label={t('Закрыть', 'Close')}
              disabled={busy}
              onClick={close}
            >
              <X size={16} />
            </button>
          </div>
          {fromBlocks ? (
            <>
              {!sources.length && (
                <p>
                  {t(
                    'Здесь появятся файлы из ответов клиента и запросов API на предыдущих шагах.',
                    'Files from earlier customer replies and API requests will appear here.',
                  )}
                </p>
              )}
              {!!sources.length && (
                <div className={s.results}>
                  {sources.map((source) => {
                    const chosen = selected.some((item) => reference(item) === source.ref)
                    return (
                      <button
                        type="button"
                        className={s.item}
                        key={source.ref}
                        disabled={chosen || (source.list && !!selected.length)}
                        aria-pressed={chosen}
                        onClick={() => choose(source)}
                      >
                        <SourceName source={source} />
                        {chosen ? <Check size={15} /> : <Plus size={15} />}
                      </button>
                    )
                  })}
                </div>
              )}
              {!!selected.length && sources.some((source) => source.list) && (
                <p>
                  {t(
                    'Чтобы прикрепить весь список, сначала уберите отдельные файлы.',
                    'To attach a whole list, remove individual files first.',
                  )}
                </p>
              )}
            </>
          ) : (
            <ServiceFiles
              key={JSON.stringify([serviceId, props.blockId])}
              serviceId={serviceId}
              selected={selected}
              busy={busy}
              onBusy={(next) => {
                setBusy(next)
                onBusyChange?.(next)
              }}
              onPick={choose}
            />
          )}
        </div>
      )}
    </div>
  )
}
