import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import type { SalesConnection } from 's1-ui-api'
import { pendingDeliveries, useTrialPayment } from '@/lib/use-sales'
import { salesApi } from '../api'
import { useLocale } from '../locale'
import { type PanelProps, useWrite } from './controls'
import s from './Settings.module.css'

export function ShopTools({
  shop,
  serviceId,
  busy,
  setBusy,
}: PanelProps & { shop: SalesConnection }) {
  const { t, locale } = useLocale()
  const trial = useTrialPayment(salesApi, serviceId)
  const [offset, setOffset] = useState(0)
  const [trialError, setTrialError] = useState(false)
  const queue = useQuery(pendingDeliveries(salesApi, serviceId, shop.test, offset))
  const write = useWrite(setBusy)
  const address = window.location.origin + '/api/sales/webhooks/yookassa/' + shop.id

  async function check() {
    setTrialError(false)
    setBusy(true)
    try {
      await trial.check()
    } catch {
      setTrialError(true)
    } finally {
      setBusy(false)
    }
  }

  function retry(paymentId: string) {
    void write
      .submit(
        () => salesApi.retrySalesPayment({ serviceId, paymentId }),
        t('Статус поставлен в очередь', 'Status queued for delivery'),
        (status) =>
          status === 409
            ? t('Статус изменился. Проверьте список.', 'The status changed. Check the list.')
            : t('Не удалось передать статус.', 'Could not retry delivery.'),
      )
      .finally(() => void queue.refetch())
  }

  return (
    <div className={s.tools}>
      <label className={s.field}>
        {t('Адрес для уведомлений в ЮKassa', 'Notification URL for YooKassa')}
        <input readOnly value={address} onFocus={(event) => event.currentTarget.select()} />
      </label>
      {shop.test && (
        <div className={s.trial}>
          <p className={s.note}>
            {t(
              'Проба на 1 ₽ без заказа. Для полной проверки откройте сценарий и нажмите «Проверить оплату».',
              'Try a ₽1 payment without an order. To test the full flow, open a workflow and select “Test payment”.',
            )}
          </p>
          <div className={s.toolbar}>
            <button
              type="button"
              className={s.secondary}
              disabled={busy || trial.busy}
              onClick={check}
            >
              {trial.busy
                ? t('Проверяем…', 'Checking…')
                : trial.pending
                  ? t('Обновить статус', 'Refresh status')
                  : t('Создать пробный платёж', 'Create trial payment')}
            </button>
            {trial.pending && trial.payment?.paymentUrl && (
              <a href={trial.payment.paymentUrl} target="_blank" rel="noopener noreferrer">
                {t('Открыть тестовую оплату', 'Open test checkout')}
              </a>
            )}
          </div>
          {trialError && (
            <p className={s.error} role="alert">
              {t(
                'Не удалось проверить платёж. Повторите попытку.',
                'Could not check the payment. Try again.',
              )}
            </p>
          )}
          {trial.payment && (
            <p className={s.note} role="status">
              {trial.pending
                ? t('Ждём подтверждения ЮKassa.', 'Waiting for YooKassa.')
                : trial.payment.status === 'succeeded'
                  ? t('Пробная оплата прошла.', 'Trial payment succeeded.')
                  : t('Пробный платёж отменён.', 'Trial payment canceled.')}
            </p>
          )}
        </div>
      )}
      <details className={s.pending}>
        <summary>
          {t('Платежи без подтверждения сценария', 'Payments awaiting workflow confirmation')}
          {queue.data?.length
            ? ' · ' + (queue.data.length === 100 ? '100+' : queue.data.length)
            : ''}
        </summary>
        <p className={s.note}>
          {t(
            'Повтор передаёт статус платежа или возврата без нового списания.',
            'Retry sends the payment or refund status without another charge.',
          )}
        </p>
        {queue.isError && (
          <p role="alert" className={s.error}>
            {t('Не удалось загрузить платежи.', 'Could not load payments.')}
          </p>
        )}
        {queue.isSuccess && !queue.data.length && (
          <p className={s.note}>{t('В очереди нет платежей.', 'There are no queued payments.')}</p>
        )}
        {write.error && (
          <p role="alert" className={s.error}>
            {write.error}
          </p>
        )}
        {queue.data?.map((payment) => (
          <div className={s.delivery} key={payment.id}>
            <strong>
              {payment.amount.value} {payment.amount.currency}
            </strong>
            <time className={s.note} dateTime={payment.createdAt}>
              {new Date(payment.createdAt).toLocaleString(locale)}
            </time>
            <p className={s.note}>
              {t('Платёж', 'Payment')} <bdi>{payment.id}</bdi>
            </p>
            <p className={s.note}>
              {t('Запуск', 'Run')} <bdi>{payment.runId}</bdi>
            </p>
            {payment.retryAvailable ? (
              <button className={s.secondary} disabled={busy} onClick={() => retry(payment.id)}>
                {payment.refundStatus === 'succeeded'
                  ? t('Передать статус возврата', 'Send refund status')
                  : payment.refundStatus === 'pending'
                    ? t('Повторить сверку возврата', 'Check refund again')
                    : t('Возобновить доставку', 'Retry delivery')}
              </button>
            ) : (
              <p className={s.note}>
                {payment.refundStatus === 'succeeded'
                  ? t('Деньги возвращены', 'Refunded')
                  : payment.refundStatus && payment.refundStatus !== 'canceled'
                    ? t('Оформляется возврат', 'Refund in progress')
                    : t('Ожидает обработки', 'Processing')}
              </p>
            )}
          </div>
        ))}
        <div className={s.toolbar}>
          <button
            className={s.secondary}
            disabled={busy || queue.isFetching}
            onClick={() => void queue.refetch()}
          >
            {queue.isFetching ? t('Загрузка…', 'Loading…') : t('Обновить', 'Refresh')}
          </button>
          {offset > 0 && (
            <button className={s.secondary} disabled={busy} onClick={() => setOffset(offset - 100)}>
              {t('Назад', 'Previous')}
            </button>
          )}
          {queue.data?.length === 100 && (
            <button className={s.secondary} disabled={busy} onClick={() => setOffset(offset + 100)}>
              {t('Далее', 'Next')}
            </button>
          )}
        </div>
      </details>
    </div>
  )
}
