import { useMutation, useQueryClient, type InfiniteData } from '@tanstack/react-query'
import { AlertDialog, DropdownMenu } from 'radix-ui'
import { useRef, useState } from 'react'
import type { ServiceClientDto, ServiceClientPageDto } from 's1-ui-api'
import { clientsApi } from './api'
import { Icon } from './Icon'
import { useLocale } from './locale'
import { replaceAccount, matchesBlockResult } from './clientState'
import s from './ClientActions.module.css'
import confirm from './Confirmation.module.css'

type Props = { account: ServiceClientDto; name: string }

function useClientBlock(account: ServiceClientDto) {
  const cache = useQueryClient()
  const { serviceId, clientId } = account
  const first = ['studio', 'first-clients', serviceId]
  const single = ['studio', 'account', serviceId, clientId]
  const audience = ['studio', 'audience', serviceId]
  const keys = [first, single, audience]

  return useMutation({
    mutationFn: async (blocked: boolean) => {
      const params = { serviceClientRequest: { serviceId, clientId } }
      const updated = blocked
        ? await clientsApi.blockClient(params)
        : await clientsApi.unblockClient(params)
      if (!matchesBlockResult(account, updated, blocked))
        throw new Error('Unexpected account status')
      return updated
    },
    retry: false,
    onSuccess: async (updated) => {
      // A list request started before the mutation may still have the old status.
      await Promise.all(keys.map((queryKey) => cache.cancelQueries({ queryKey })))
      cache.setQueryData(single, updated)
      cache.setQueryData<ServiceClientPageDto>(
        first,
        (page) => page && replaceAccount(page, updated),
      )
      cache.setQueriesData<InfiniteData<ServiceClientPageDto>>(
        { queryKey: audience },
        (data) =>
          data && {
            ...data,
            pages: data.pages.map((page) => replaceAccount(page, updated)),
          },
      )
    },
    onSettled: () => {
      // Rebuild filtered pages after membership changes, including lost responses.
      for (const queryKey of [
        ...keys,
        ['clients', serviceId],
        ['studio', 'dialogs', serviceId],
        ['studio', 'dialog', serviceId],
      ])
        void cache.invalidateQueries({ queryKey })
    },
  })
}

export function ClientActions({ account, name }: Props) {
  const { t } = useLocale()
  const trigger = useRef<HTMLButtonElement>(null)
  const action = useClientBlock(account)
  // Keep the intended action stable if the account changes while confirmation is open.
  const [target, setTarget] = useState<boolean>()
  const block = target ?? !account.blocked
  const label = block ? t('Заблокировать', 'Block') : t('Разблокировать', 'Unblock')
  const title = block
    ? t('Заблокировать клиента?', 'Block customer?')
    : t('Разблокировать клиента?', 'Unblock customer?')
  const current = target === account.blocked
  const close = () => setTarget(undefined)
  return (
    <>
      <DropdownMenu.Root modal={false}>
        <DropdownMenu.Trigger
          ref={trigger}
          className={s.trigger}
          aria-label={t('Действия с клиентом', 'Customer actions') + ' · ' + name}
        >
          <Icon name="more" size={18} />
        </DropdownMenu.Trigger>
        <DropdownMenu.Content
          className={s.menu}
          align="end"
          sideOffset={6}
          collisionPadding={10}
          onCloseAutoFocus={(event) => {
            if (target !== undefined) event.preventDefault()
          }}
        >
          <DropdownMenu.Item
            onSelect={() => {
              action.reset()
              setTarget(!account.blocked)
            }}
          >
            <Icon name={account.blocked ? 'done' : 'x'} size={17} />
            {account.blocked
              ? t('Разблокировать клиента', 'Unblock customer')
              : t('Заблокировать клиента', 'Block customer')}
          </DropdownMenu.Item>
        </DropdownMenu.Content>
      </DropdownMenu.Root>
      <AlertDialog.Root
        open={target !== undefined}
        onOpenChange={(open) => {
          if (!open && !action.isPending) close()
        }}
      >
        <AlertDialog.Portal>
          <AlertDialog.Overlay className={confirm.overlay} />
          <AlertDialog.Content
            className={confirm.dialog}
            onCloseAutoFocus={(event) => {
              event.preventDefault()
              trigger.current?.focus({ preventScroll: true })
            }}
          >
            <AlertDialog.Title>{title}</AlertDialog.Title>
            <AlertDialog.Description>
              <strong>{name}</strong>
              <br />
              {block
                ? t(
                    'В этом сервисе сотрудники больше не смогут отвечать клиенту, а сценарии перестанут обрабатывать его новые сообщения. Переписка сохранится.',
                    'Staff will no longer be able to reply in this service. Workflows will stop processing new messages from this customer. Conversation history will be kept.',
                  )
                : t(
                    'Блокировка в этом сервисе будет снята. Сообщения за время блокировки не запустят сценарии повторно.',
                    'The block in this service will be lifted. Messages received during the block will not be replayed.',
                  )}
            </AlertDialog.Description>
            {action.isError && !current && (
              <p role="alert">
                {t(
                  'Не удалось подтвердить изменение. Проверьте подключение и попробуйте ещё раз.',
                  'Could not confirm the change. Check your connection and try again.',
                )}
              </p>
            )}
            {current && !action.isPending && (
              <p role="status">
                {block
                  ? t('Клиент уже заблокирован.', 'The customer is already blocked.')
                  : t('Блокировка уже снята.', 'The customer is already unblocked.')}
              </p>
            )}
            <div>
              <AlertDialog.Cancel disabled={action.isPending}>
                {current ? t('Закрыть', 'Close') : t('Отмена', 'Cancel')}
              </AlertDialog.Cancel>
              {!current && (
                <button
                  type="button"
                  disabled={action.isPending}
                  onClick={() => {
                    if (target !== undefined && !action.isPending)
                      action.mutate(target, { onSuccess: close })
                  }}
                >
                  {action.isPending ? t('Сохраняем…', 'Saving…') : label}
                </button>
              )}
            </div>
          </AlertDialog.Content>
        </AlertDialog.Portal>
      </AlertDialog.Root>
    </>
  )
}
