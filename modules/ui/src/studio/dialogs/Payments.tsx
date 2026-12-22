import { useInfiniteQuery, useQueryClient, type InfiniteData } from '@tanstack/react-query'
import { Dialog } from 'radix-ui'
import { useLayoutEffect, useRef, useState } from 'react'
import { ResponseError, type SalesOperationStatus, type SalesPayment } from 's1-ui-api'
import { salesApi } from '@/studio/api'
import { useLocale } from '@/studio/locale'
import { Skeleton } from '../Skeleton'
import { Avatar } from '../Avatar'
import { Icon } from '../Icon'
import confirm from '../Confirmation.module.css'
import { RefundActions, useRefund } from './Refund'
import s from './Payments.module.css'

interface Scope {
  serviceId: string
  clientId: string
  clientName: string
}

const pageSize = 100
const visibleStep = 5

export function Payments({ serviceId, clientId, clientName }: Scope) {
  if (!serviceId?.trim() || !clientId?.trim()) return null
  return (
    <History
      key={serviceId + ':' + clientId}
      serviceId={serviceId}
      clientId={clientId}
      clientName={clientName}
    />
  )
}

function accessDenied(cause: unknown) {
  return cause instanceof ResponseError && [401, 403].includes(cause.response.status)
}

function History({ serviceId, clientId, clientName }: Scope) {
  const { t, locale } = useLocale()
  const section = useRef<HTMLElement>(null)
  const cache = useQueryClient()
  const queryKey = ['studio', 'payments', serviceId, clientId]
  const [limit, setLimit] = useState(visibleStep)
  const list = useInfiniteQuery({
    queryKey,
    initialPageParam: 0,
    refetchOnWindowFocus: true,
    retry: (count, cause) => !accessDenied(cause) && count < 1,
    queryFn: async ({ pageParam, signal }) => {
      const page = await salesApi.listSalesPayments(
        { serviceId, clientId, offset: pageParam },
        { signal },
      )
      if (page.some((item) => item.serviceId !== serviceId || item.clientId !== clientId)) {
        throw new Error('Payment history scope mismatch')
      }
      return page
    },
    getNextPageParam: (last, _, offset) =>
      last.length === pageSize ? offset + pageSize : undefined,
  })
  const payments = [...new Map(list.data?.pages.flat().map((item) => [item.id, item])).values()]

  function updatePayment(updated: SalesPayment) {
    void cache.cancelQueries({ queryKey })
    cache.setQueryData<InfiniteData<SalesPayment[]>>(
      queryKey,
      (current) =>
        current && {
          ...current,
          pages: current.pages.map((page) =>
            page.map((item) => (item.id === updated.id ? updated : item)),
          ),
        },
    )
  }

  async function showMore() {
    if (payments.length <= limit && list.hasNextPage) {
      const result = await list.fetchNextPage()
      if (result.isError) return
    }
    setLimit((previous) => previous + visibleStep)
  }

  const denied = accessDenied(list.error)
  const title = t('Счета', 'Invoices')
  useLayoutEffect(() => {
    const panel = section.current
    if (!panel) return
    const rows = Array.from(panel.querySelectorAll<HTMLButtonElement>('button[data-invoice]'))
    if (!rows.length) return
    const overflows = (row: HTMLButtonElement) => row.scrollWidth > row.clientWidth
    const fit = () => {
      // Keep columns aligned across the list. Give up decorative icons before text.
      for (const row of rows) delete row.dataset.compact
      for (const mode of ['full', 'plain', 'text']) {
        panel.dataset.mode = mode
        if (!rows.some(overflows)) return
      }
      const longRows = rows.filter(overflows)
      for (const row of longRows) row.dataset.compact = 'text'
      for (const row of longRows.filter(overflows)) row.dataset.compact = 'icon'
    }
    const observer = new ResizeObserver(fit)
    observer.observe(panel)
    fit()
    return () => observer.disconnect()
  }, [list.data, limit, locale, denied])

  return (
    <section ref={section} className={s.section} aria-label={title}>
      <h3>{title}</h3>
      {list.isPending && (
        <div
          role="status"
          aria-label={t('Загрузка счетов', 'Loading invoices')}
          className={s.placeholder}
        >
          <Skeleton width="36%" height={12} />
          <Skeleton width="24%" height={12} />
          <Skeleton width="27%" height={12} />
        </div>
      )}
      {list.isSuccess && !payments.length && (
        <p role="status">{t('Счетов пока нет', 'No invoices yet')}</p>
      )}
      {!denied &&
        payments
          .slice(0, limit)
          .map((item) => (
            <Payment
              key={JSON.stringify([
                item.id,
                item.orderId,
                item.amount.value,
                item.amount.currency,
                clientName,
              ])}
              payment={item}
              clientName={clientName}
              onUpdated={updatePayment}
            />
          ))}
      {list.isError ? (
        <div role="alert" className={denied ? undefined : s.error}>
          <p>
            {denied
              ? t('Нет доступа к счетам', 'You do not have access to invoices')
              : list.data
                ? t('Не удалось обновить счета', 'Could not refresh invoices')
                : t('Не удалось загрузить счета', 'Could not load invoices')}
          </p>
          <button
            type="button"
            className={s.more}
            disabled={list.isFetching}
            onClick={() => void (list.isFetchNextPageError ? showMore() : list.refetch())}
          >
            {t('Повторить', 'Try again')}
          </button>
        </div>
      ) : (
        (payments.length > limit || list.hasNextPage) && (
          <button
            type="button"
            className={s.more}
            disabled={list.isFetching}
            onClick={() => void showMore()}
          >
            {list.isFetchingNextPage ? (
              <span role="status" aria-label={t('Загрузка счетов', 'Loading invoices')}>
                <Skeleton width={82} height={19} />
              </span>
            ) : (
              t('Показать ещё', 'Show more')
            )}
          </button>
        )
      )}
    </section>
  )
}

function Payment({
  payment,
  clientName,
  onUpdated,
}: {
  payment: SalesPayment
  clientName: string
  onUpdated: (next: SalesPayment) => void
}) {
  const { t, locale } = useLocale()
  const [open, setOpen] = useState(false)
  const review = useRefund(payment, onUpdated)
  const statuses: Record<SalesOperationStatus, string> = {
    creating: t('Создаётся', 'Creating'),
    pending: t('Ожидает оплаты', 'Awaiting payment'),
    succeeded: t('Оплачено', 'Paid'),
    canceled: t('Отменено', 'Canceled'),
  }
  const refunds: Record<SalesOperationStatus, string> = {
    creating: t('Возврат создаётся', 'Creating refund'),
    pending: t('Возврат в обработке', 'Refund pending'),
    succeeded: t('Возвращено', 'Refunded'),
    canceled: t('Возврат отменён', 'Refund canceled'),
  }
  const unknown = t('Статус неизвестен', 'Unknown status')
  const status = statuses[payment.status] ?? unknown
  const refund = payment.refundStatus ? (refunds[payment.refundStatus] ?? unknown) : null
  const label = refund ?? status
  const shortLabel =
    payment.refundStatus === 'pending'
      ? t('Идёт возврат', 'Refund pending')
      : !refund && payment.status === 'pending'
        ? t('Ожидает', 'Pending')
        : label
  const state = payment.refundStatus ?? payment.status
  const mark = {
    creating: 'clock',
    pending: 'clock',
    succeeded: refund ? 'undo' : 'done',
    canceled: 'x',
  } as const
  const money = new Intl.NumberFormat(locale, {
    style: 'currency',
    currency: payment.amount.currency,
    currencyDisplay: 'narrowSymbol',
    minimumFractionDigits: payment.amount.value.endsWith('.00') ? 0 : 2,
  }).format(Number(payment.amount.value))
  const created = new Date(payment.createdAt)
  const hasDate = Number.isFinite(created.getTime())
  const timestamp = hasDate
    ? created.toLocaleString(locale, { dateStyle: 'medium', timeStyle: 'short' })
    : '—'
  const date = hasDate
    ? created.toLocaleDateString(locale, {
        day: '2-digit',
        month: '2-digit',
        year: created.getFullYear() === new Date().getFullYear() ? undefined : '2-digit',
      })
    : null

  const canRefund = payment.status === 'succeeded' && !payment.refundStatus && !!clientName.trim()
  const reviewing = canRefund && review.confirming
  const heading = reviewing
    ? t('Вернуть ' + money + '?', 'Refund ' + money + '?')
    : t('Счёт на ' + money, 'Invoice for ' + money)

  return (
    <Dialog.Root
      open={open}
      onOpenChange={(next) => {
        if (review.busy) return
        if (!next) review.back()
        setOpen(next)
      }}
    >
      <Dialog.Trigger
        data-invoice=""
        className={s.entry}
        title={timestamp + ' · ' + label}
        aria-label={[money, timestamp, label].join(', ')}
      >
        <Icon name="card" size={16} className={s.card} />
        <b>{money}</b>
        {date && (
          <time dateTime={created.toISOString()}>
            {date} {created.toLocaleTimeString(locale, { timeStyle: 'short', hourCycle: 'h23' })}
          </time>
        )}
        <span className={s.state} data-paid={!refund && state === 'succeeded'}>
          <span className={s.label}>{shortLabel}</span>
          <Icon name={mark[state] ?? 'info'} size={16} className={s.mark} />
        </span>
        <Icon name="r" size={13} className={s.arrow} />
      </Dialog.Trigger>
      <Dialog.Portal>
        <Dialog.Overlay className={confirm.overlay} />
        <Dialog.Content className={s.receipt} role={reviewing ? 'alertdialog' : 'dialog'}>
          <header>
            <Dialog.Title>{heading}</Dialog.Title>
            <Dialog.Close
              className={s.close}
              disabled={review.busy}
              aria-label={t('Закрыть', 'Close')}
            >
              <Icon name="x" />
            </Dialog.Close>
          </header>
          <div className={s.panel}>
            {reviewing ? (
              <Dialog.Description className={s.review}>
                <Avatar name={clientName} id={payment.clientId} size={40} />
                <b>{clientName}</b>
                <span>
                  {t('Заказ', 'Order')} <bdi>{payment.orderId}</bdi> · {timestamp}
                </span>
                <span className={s.caution}>
                  {t(
                    'Клиенту вернётся вся сумма платежа.',
                    'The customer will receive the full amount.',
                  )}
                  <br />
                  {t('Отменить возврат нельзя.', 'This refund cannot be undone.')}
                </span>
              </Dialog.Description>
            ) : (
              <>
                <Dialog.Description className={s.recipient}>
                  <Avatar name={clientName} id={payment.clientId} size={36} />
                  <b>{clientName}</b>
                </Dialog.Description>
                <dl>
                  <div>
                    <dt>{t('Создан', 'Created')}</dt>
                    <dd>{timestamp}</dd>
                  </div>
                  <div>
                    <dt>{t('Статус', 'Status')}</dt>
                    <dd>{status}</dd>
                  </div>
                  {refund && (
                    <div>
                      <dt>{t('Возврат', 'Refund')}</dt>
                      <dd aria-live="polite">{refund}</dd>
                    </div>
                  )}
                  <div>
                    <dt>{t('Номер заказа', 'Order ID')}</dt>
                    <dd>{payment.orderId}</dd>
                  </div>
                  <div>
                    <dt>{t('Номер платежа', 'Payment ID')}</dt>
                    <dd>{payment.id}</dd>
                  </div>
                </dl>
              </>
            )}
            {reviewing && review.message && (
              <p className={s.notice} role={review.busy ? 'status' : 'alert'}>
                {review.message}
              </p>
            )}
          </div>
          {canRefund && <RefundActions review={review} money={money} />}
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  )
}
