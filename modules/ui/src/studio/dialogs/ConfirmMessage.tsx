import { AlertDialog } from 'radix-ui'
import { Icon } from '../Icon'
import { useLocale } from '../locale'
import type { Draft } from './drafts'
import confirm from '../Confirmation.module.css'
import s from './Dialogs.module.css'

interface Props {
  name: string
  inbound: boolean
  draft: Draft
  cancel: () => void
  send: () => void
}

export function ConfirmMessage({ name, inbound, draft, cancel, send }: Props) {
  const { t } = useLocale()
  return (
    <AlertDialog.Root
      open
      onOpenChange={(open) => {
        if (!open) cancel()
      }}
    >
      <AlertDialog.Portal>
        <AlertDialog.Overlay className={confirm.overlay} />
        <AlertDialog.Content className={confirm.dialog}>
          <AlertDialog.Title>
            {inbound
              ? t('Отправить от лица клиента?', 'Send as the customer?')
              : t('Отправить ещё раз?', 'Send again?')}
          </AlertDialog.Title>
          <AlertDialog.Description>
            {inbound &&
              t(
                'Сообщение сохранится как входящее и может запустить сценарий. Сценарий может изменить данные, выставить счёт или отправить ответ клиенту.',
                'This will be recorded as an incoming message. It may trigger a workflow, change data, issue an invoice or send a reply to the customer.',
              )}
            {draft.error === 'unknown' &&
              t(
                ' Предыдущее сообщение могло уже уйти. Повторная отправка может создать дубликат.',
                ' The previous message may have been sent. Sending it again could create a duplicate.',
              )}
          </AlertDialog.Description>
          <section className={s.sendPreview}>
            <strong dir="auto">{name}</strong>
            {draft.text.trim() && <div dir="auto">{draft.text.trim()}</div>}
            {draft.attachments?.map(({ file, key }) => (
              <span key={key}>
                <Icon name="file" size={15} />
                <bdi>{file.name}</bdi>
              </span>
            ))}
          </section>
          <div>
            <AlertDialog.Cancel>{t('Отмена', 'Cancel')}</AlertDialog.Cancel>
            <AlertDialog.Action onClick={send}>
              {inbound
                ? t('Отправить от лица клиента', 'Send as customer')
                : t('Отправить ещё раз', 'Send again')}
            </AlertDialog.Action>
          </div>
        </AlertDialog.Content>
      </AlertDialog.Portal>
    </AlertDialog.Root>
  )
}
