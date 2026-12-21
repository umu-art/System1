import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { salesApi } from '@/studio/api'
import { useLocale } from '@/studio/locale'
import {
  Actions,
  Feedback,
  LoadError,
  SecretField,
  statusCode,
  useWrite,
  type PanelProps,
} from './controls'
import yookassa from './yookassa.svg'
import { Icon } from '../Icon'
import s from './Settings.module.css'

function validReturnUrl(value: string) {
  try {
    const url = new URL(value)
    return /^https:\/\//i.test(value) && !!url.hostname && !url.username && !url.password
  } catch {
    return false
  }
}

export function Payments({ serviceId, busy, setBusy }: PanelProps) {
  const { t } = useLocale()
  const client = useQueryClient()
  const key = ['studio', 'sales-connection', serviceId]
  const connection = useQuery({
    queryKey: key,
    retry: false,
    queryFn: async ({ signal }) => {
      try {
        return await salesApi.getSalesConnection({ serviceId }, { signal })
      } catch (error) {
        if (statusCode(error) === 404) return null
        throw error
      }
    },
  })
  const shop = connection.data
  const [shopId, setShopId] = useState('')
  const [editing, setEditing] = useState(false)
  const write = useWrite(setBusy)
  const replacing = !!shop && !!shopId.trim() && shopId.trim() !== shop.shopId
  const label = replacing
    ? t('Сменить магазин', 'Switch store')
    : shop
      ? t('Сохранить', 'Save')
      : t('Подключить магазин', 'Connect store')

  function edit(open: boolean) {
    setEditing(open)
    setShopId(shop?.shopId ?? '')
    write.clear()
  }

  function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    const form = new FormData(event.currentTarget)
    const secretKey = String(form.get('secret') ?? '').trim()
    const returnUrl = String(form.get('returnUrl') ?? '').trim()
    if (!shopId.trim() || !secretKey) {
      write.setError(
        t('Укажите номер магазина и секретный ключ.', 'Enter the shop ID and secret key.'),
      )
      return
    }
    if (!validReturnUrl(returnUrl)) {
      write.setError(
        t(
          'Укажите полный HTTPS-адрес возврата без логина и пароля.',
          'Enter a full HTTPS return URL without a username or password.',
        ),
      )
      return
    }
    void write.submit(
      async () => {
        const result = await salesApi.connectSalesShop({
          serviceId,
          salesConnectionSettings: { shopId: shopId.trim(), secretKey, returnUrl },
        })
        await client.cancelQueries({ queryKey: key })
        client.setQueryData(key, result)
        setEditing(false)
      },
      shop ? t('Настройки сохранены', 'Settings saved') : t('Магазин подключён', 'Store connected'),
      (status) => {
        if (status === 422)
          return t(
            'ЮKassa не подтвердила доступ. Проверьте номер магазина, ключ и режим работы магазина.',
            'YooKassa could not verify access. Check the shop ID, key and store mode.',
          )
        if (status === 400)
          return t('Проверьте реквизиты и адрес возврата.', 'Check the credentials and return URL.')
        return t(
          'Не удалось подтвердить подключение. Проверьте настройки магазина перед повтором.',
          'Could not confirm the connection. Check the store settings before trying again.',
        )
      },
    )
  }

  return (
    <>
      <div className={s.heading}>
        <h2 tabIndex={-1}>{t('Оплата', 'Payments')}</h2>
      </div>
      <Feedback message={write.notice} />
      {connection.isPending && (
        <p role="status" className={s.empty}>
          {t('Загрузка подключения…', 'Loading connection…')}
        </p>
      )}
      {connection.isError && (
        <LoadError onRetry={() => void connection.refetch()}>
          {t('Не удалось загрузить настройки оплаты.', 'Could not load payment settings.')}
        </LoadError>
      )}
      {shop !== undefined && (
        <div className={s.list}>
          <div>
            <div className={s.row}>
              <span className={s.shopIcon}>
                <img src={yookassa} width={29} height={29} alt="" />
              </span>
              <div className={s.details}>
                <h3>{t('ЮKassa', 'YooKassa')}</h3>
                <p className={s.note}>
                  {shop ? (
                    <>
                      {shop.test
                        ? t('Тестовый магазин №', 'Test store #')
                        : t('Магазин №', 'Store #')}
                      {shop.shopId}
                    </>
                  ) : (
                    t('Принимайте платежи в сценариях', 'Accept payments in your workflows')
                  )}
                </p>
              </div>
              {shop && (
                <span className={s.connected}>
                  <Icon name="check" size={14} />
                  {t('Подключён', 'Connected')}
                </span>
              )}
              <button
                type="button"
                disabled={busy}
                aria-expanded={editing}
                className={shop || editing ? s.secondary : s.primary}
                onClick={() => edit(!editing)}
              >
                {editing
                  ? t('Свернуть', 'Collapse')
                  : shop
                    ? t('Настроить', 'Manage')
                    : t('Подключить', 'Connect')}
              </button>
            </div>
            {editing && (
              <form
                className={s.form}
                onSubmit={save}
                autoComplete="off"
                onInput={() => write.setError('')}
                onKeyDown={(event) => {
                  if (!busy && event.key === 'Escape') edit(false)
                }}
              >
                <fieldset disabled={busy}>
                  <label className={s.field}>
                    {t('Номер магазина (shopId)', 'Shop ID (shopId)')}
                    <input
                      required
                      inputMode="numeric"
                      autoFocus
                      name="shopId"
                      placeholder={t('Введите номер магазина', 'Enter the shop ID')}
                      value={shopId}
                      onChange={(event) => setShopId(event.target.value)}
                    />
                  </label>
                  <SecretField
                    label={
                      shop
                        ? t('Новый секретный ключ', 'New secret key')
                        : t('Секретный ключ', 'Secret key')
                    }
                    placeholder={t('Вставьте ключ из ЮKassa', 'Paste the key from YooKassa')}
                    hint={t(
                      'Скопируйте ключ в личном кабинете ЮKassa.',
                      'Copy the key from your YooKassa account.',
                    )}
                  />
                  <label className={s.field}>
                    {t('Куда вернуть покупателя после оплаты', 'Payment return URL')}
                    <input
                      required
                      type="url"
                      name="returnUrl"
                      placeholder="https://"
                      defaultValue={shop?.returnUrl}
                      spellCheck={false}
                      autoCapitalize="none"
                    />
                    <span className={s.note}>
                      {t(
                        'Один адрес для всех каналов этого магазина.',
                        'The same URL applies to all channels using this store.',
                      )}
                    </span>
                  </label>
                  {replacing && (
                    <p className={s.warning} role="status">
                      {t(
                        'Новые платежи будут идти через магазин №',
                        'New payments will go to store #',
                      )}
                      {shopId.trim()}
                      {t(' вместо №', ' instead of #')}
                      {shop?.shopId}.
                    </p>
                  )}
                  {write.error && (
                    <p className={s.error} role="alert">
                      {write.error}
                    </p>
                  )}
                  <Actions busy={busy} onCancel={() => edit(false)}>
                    {label}
                  </Actions>
                </fieldset>
              </form>
            )}
          </div>
        </div>
      )}
    </>
  )
}
