import { DropdownMenu } from 'radix-ui'
import { useRef } from 'react'
import type { MessageDirection } from 's1-ui-api'
import { Icon } from '../Icon'
import { useLocale } from '../locale'
import s from './Dialogs.module.css'

type Props = {
  direction: MessageDirection
  disabled: boolean
  change: (direction: MessageDirection) => void
  add: (files: FileList, media: boolean) => void
}

export function ComposeTools({ direction, disabled, change, add }: Props) {
  const { t } = useLocale()
  const media = useRef<HTMLInputElement>(null)
  const document = useRef<HTMLInputElement>(null)
  const attach = t('Прикрепить', 'Attach')
  const choices = [
    {
      label: t('Фото или видео', 'Photo or video'),
      icon: 'photo',
      ref: media,
      accept: 'image/*,video/*',
    },
    { label: t('Файл', 'File'), icon: 'file', ref: document, accept: undefined },
  ] as const
  const modes = [
    { value: 'outbound', icon: 'chat', label: t('Ответить клиенту', 'Reply to customer') },
    { value: 'inbound', icon: 'person', label: t('Написать от лица клиента', 'Write as customer') },
  ] as const

  return (
    <>
      {choices.map(({ ref, accept, icon }) => (
        <input
          key={icon}
          type="file"
          hidden
          multiple
          ref={ref}
          accept={accept}
          disabled={disabled}
          onChange={(e) => {
            const input = e.currentTarget
            if (input.files?.length) add(input.files, ref === media)
            input.value = ''
          }}
        />
      ))}
      <DropdownMenu.Root modal={false}>
        <DropdownMenu.Trigger
          type="button"
          className={s.add}
          aria-label={attach}
          title={attach}
          disabled={disabled}
        >
          <Icon name="plus" />
        </DropdownMenu.Trigger>
        <DropdownMenu.Content
          className={s.pop}
          side="top"
          align="start"
          sideOffset={6}
          collisionPadding={10}
        >
          {choices.map(({ label, icon, ref }) => (
            <DropdownMenu.Item key={icon} onSelect={() => ref.current?.click()}>
              <Icon name={icon} size={17} />
              {label}
            </DropdownMenu.Item>
          ))}
        </DropdownMenu.Content>
      </DropdownMenu.Root>
      <DropdownMenu.Root modal={false}>
        <DropdownMenu.Trigger type="button" className={s.mode} disabled={disabled}>
          <Icon name="down" size={16} />
          {direction === 'inbound' ? t('От лица клиента', 'As customer') : t('Ответить', 'Reply')}
        </DropdownMenu.Trigger>
        <DropdownMenu.Content
          className={s.pop}
          side="top"
          align="start"
          sideOffset={6}
          collisionPadding={10}
        >
          <DropdownMenu.RadioGroup value={direction}>
            {modes.map(({ label, icon, value }) => (
              <DropdownMenu.RadioItem key={value} value={value} onSelect={() => change(value)}>
                <Icon name={icon} size={17} />
                {label}
                <DropdownMenu.ItemIndicator className={s.checked}>
                  <Icon name="check" size={16} />
                </DropdownMenu.ItemIndicator>
              </DropdownMenu.RadioItem>
            ))}
          </DropdownMenu.RadioGroup>
        </DropdownMenu.Content>
      </DropdownMenu.Root>
    </>
  )
}
