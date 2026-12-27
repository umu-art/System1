import { useQueryClient } from '@tanstack/react-query'
import { useLayoutEffect, useRef, useState } from 'react'
import { ResponseError, type MessageDirection } from 's1-ui-api'
import { historyKey, withSentMessage, type History } from './history'
import { messagesApi } from '../api'
import { Icon } from '../Icon'
import { useLocale } from '../locale'
import { filesApi } from '../messages/files'
import { useDrafts, type Draft } from './drafts'
import { AttachmentList } from './AttachmentList'
import { ComposeTools } from './ComposeTools'
import { ConfirmMessage } from './ConfirmMessage'
import {
  attachmentFor,
  draftKey,
  messageRequest,
  prepareFiles,
  type Recipient,
  type Attachment,
} from './compose'
import s from './Dialogs.module.css'

export function Composer({ name, ...recipient }: Recipient & { name: string }) {
  const { serviceId, dialogId } = recipient
  const { t } = useLocale()
  const client = useQueryClient()
  const { drafts, update } = useDrafts()
  const [direction, setDirection] = useState<MessageDirection>(() =>
    !drafts[draftKey(recipient, 'outbound')] && drafts[draftKey(recipient, 'inbound')]
      ? 'inbound'
      : 'outbound',
  )
  const [confirmation, setConfirmation] = useState<Draft>()
  const key = draftKey(recipient, direction)
  const draft: Draft = drafts[key] ?? { text: '' }
  const { text, sending, attachments = [], error, failed } = draft
  const input = useRef<HTMLTextAreaElement>(null)
  const lock = useRef(false)
  const inbound = direction === 'inbound'
  const ready = !sending && !!(text.trim() || attachments.length)
  const uploadingIndex = sending ? attachments.findIndex((item) => !item.id) : -1
  const sendingLabel =
    uploadingIndex !== -1
      ? attachments.length === 1
        ? t('Загружаем файл…', 'Uploading file…')
        : t(
            `Загружаем ${uploadingIndex + 1} из ${attachments.length}…`,
            `Uploading ${uploadingIndex + 1} of ${attachments.length}…`,
          )
      : t('Отправляем…', 'Sending…')
  const placeholder = inbound
    ? t('Написать от лица клиента…', 'Write as the customer…')
    : t('Написать сообщение…', 'Write a message…')
  const sendLabel = inbound
    ? t('Отправить от лица клиента', 'Send as customer')
    : t('Отправить', 'Send')
  const filename = attachments.find((item) => item.key === failed)?.file.name
  const errors = {
    upload: t(
      'Не удалось загрузить файл. Повторите отправку или выберите другой файл.',
      'Upload failed. Try sending again or choose another file.',
    ),
    size: t(
      'Файл слишком большой. Выберите файл поменьше.',
      'The file is too large. Select a smaller file.',
    ),
    unknown: t(
      'Нет подтверждения отправки. Проверьте последние сообщения перед повтором.',
      'The send was not confirmed. Check recent messages before trying again.',
    ),
    send: t(
      'Не удалось отправить сообщение. Проверьте, доступен ли диалог.',
      'Message not sent. Check that the conversation is available.',
    ),
  }
  useLayoutEffect(() => {
    if (!input.current) return
    input.current.style.height = 'auto'
    input.current.style.height = input.current.scrollHeight + 'px'
  }, [text, direction])

  function edit(text: string, attachments: Attachment[]) {
    if (sending || confirmation) return
    const keepFailure = failed && attachments.some((item) => item.key === failed)
    update(key, {
      text,
      attachments,
      failed: keepFailure ? failed : undefined,
      error: keepFailure || error === 'unknown' ? error : undefined,
    })
  }
  function add(files: FileList, media: boolean) {
    edit(text, [...attachments, ...Array.from(files, (file) => attachmentFor(file, media))])
  }
  function requestSend() {
    if (!ready || lock.current || confirmation) return
    if (inbound || error === 'unknown') setConfirmation(draft)
    else void submit()
  }
  async function submit() {
    if (!ready || lock.current) return
    // Approval is only valid for the exact draft shown to the operator.
    if ((inbound || error === 'unknown') && confirmation !== draft) return
    lock.current = true
    setConfirmation(undefined)
    update(key, { text, attachments, sending: true })
    const queryKey = historyKey(serviceId, dialogId)
    let files = attachments
    try {
      const prepared = await prepareFiles(
        recipient,
        attachments,
        ({ file, kind }) =>
          filesApi.uploadFile({
            serviceId,
            dialogId,
            kind,
            name: file.name,
            body: file,
            mimeType: file.type || 'application/octet-stream',
          }),
        (files) => update(key, { text, attachments: files, sending: true }),
      )
      files = prepared.files
      if (!prepared.ok) {
        const tooLarge =
          prepared.cause instanceof ResponseError && prepared.cause.response.status === 413
        update(key, {
          text,
          attachments: files,
          failed: prepared.failed.key,
          error: tooLarge ? 'size' : 'upload',
        })
        return
      }
      const message = await messagesApi.createMessage({
        createMessageRequest: messageRequest(recipient, direction, text, prepared.ids),
      })
      update(
        key,
        message.deliveryStatus === 'failed'
          ? { text, attachments: files, error: 'send' }
          : { text: '' },
      )
      await client.cancelQueries({ queryKey })
      if (message.dialogId === dialogId) {
        client.setQueryData<History>(queryKey, (previous) => withSentMessage(previous, message))
      }
      void client.invalidateQueries({ queryKey: ['studio', 'dialogs', serviceId] })
      void client.invalidateQueries({ queryKey: ['studio', 'messages', serviceId, 'recent'] })
      void client.invalidateQueries({ queryKey: ['dialogs', serviceId] })
      void client.invalidateQueries({ queryKey: ['messages', serviceId, dialogId] })
    } catch (cause) {
      const rejected = cause instanceof ResponseError && cause.response.status < 500
      update(key, { text, attachments: files, error: rejected ? 'send' : 'unknown' })
      if (cause instanceof ResponseError && cause.response.status === 409) {
        void client.invalidateQueries({ queryKey: ['studio', 'dialogs', serviceId] })
        void client.invalidateQueries({ queryKey: ['studio', 'dialog', serviceId] })
      }
    } finally {
      lock.current = false
      void client.invalidateQueries({ queryKey })
    }
  }

  return (
    <form
      autoComplete="off"
      className={s.composerWrap}
      onSubmit={(event) => {
        event.preventDefault()
        requestSend()
      }}
    >
      <div className={s.composer} data-inbound={inbound}>
        {error && (
          <p role="alert" className={s.error}>
            {filename && (
              <>
                <bdi>{filename}</bdi> ·{' '}
              </>
            )}
            {errors[error]}
          </p>
        )}
        {attachments.length > 0 && (
          <AttachmentList
            files={attachments}
            disabled={!!sending}
            uploading={attachments[uploadingIndex]?.key}
            failed={failed}
            remove={(key) =>
              edit(
                text,
                attachments.filter((item) => item.key !== key),
              )
            }
          />
        )}
        <textarea
          rows={1}
          ref={input}
          readOnly={sending}
          value={text}
          dir="auto"
          aria-label={placeholder}
          placeholder={placeholder}
          onChange={(event) => edit(event.target.value, attachments)}
          onPaste={(event) => {
            if (!event.clipboardData.files.length) return
            event.preventDefault()
            add(event.clipboardData.files, true)
          }}
          onKeyDown={(event) => {
            if (
              event.key === 'Enter' &&
              !event.shiftKey &&
              !event.nativeEvent.isComposing &&
              !window.matchMedia('(pointer: coarse)').matches
            ) {
              event.preventDefault()
              requestSend()
            }
          }}
        />
        <div className={s.tools}>
          <ComposeTools
            disabled={!!sending}
            direction={direction}
            change={setDirection}
            add={add}
          />
          {sending && (
            <span className={s.sending} role="status">
              {sendingLabel}
            </span>
          )}
          <button
            className={s.send}
            type="submit"
            title={sendLabel}
            aria-label={sendLabel}
            disabled={!ready}
          >
            <Icon name="up" size={19} />
          </button>
        </div>
      </div>
      {confirmation && confirmation === draft && (
        <ConfirmMessage
          name={name}
          inbound={inbound}
          draft={draft}
          cancel={() => setConfirmation(undefined)}
          send={() => void submit()}
        />
      )}
    </form>
  )
}
