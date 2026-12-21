import { useEffect, useRef, useState } from 'react'
import { ResponseError, type SalesPayment } from 's1-ui-api'
import { salesApi } from '@/studio/api'
import { useLocale } from '@/studio/locale'
import s from './Refund.module.css'

type Step =
  | 'confirm'
  | 'checking'
  | 'sending'
  | 'changed'
  | 'unavailable'
  | 'unknown'
  | 'retry'
  | 'noKey'
  | 'denied'

function requestKey(paymentId: string) {
  const name = 's1:refund:' + paymentId
  const saved = sessionStorage.getItem(name)
  if (saved) return saved
  const key = crypto.randomUUID()
  sessionStorage.setItem(name, key)
  return key
}

function samePayment(current: SalesPayment, expected: SalesPayment) {
  return (
    current.id === expected.id &&
    current.serviceId === expected.serviceId &&
    current.clientId === expected.clientId &&
    current.orderId === expected.orderId &&
    current.amount?.currency === expected.amount.currency &&
    current.amount.value === expected.amount.value
  )
}

export function useRefund(payment: SalesPayment, onUpdated: (updated: SalesPayment) => void) {
  const { t } = useLocale()
  const [confirming, setConfirming] = useState(false)
  const [step, setStep] = useState<Step>('confirm')
  const active = useRef<AbortController | null>(null)
  useEffect(() => () => active.current?.abort(), [])

  const busy = step === 'checking' || step === 'sending'
  const blocked = step === 'changed' || step === 'noKey' || step === 'denied'
  const verifyOnly = step === 'unknown' || step === 'unavailable'
  const messages = {
    confirm: '',
    checking: t('Проверяем статус…', 'Checking status…'),
    sending: t('Отправляем запрос…', 'Requesting refund…'),
    changed: t(
      'Данные платежа изменились. Откройте счёт заново.',
      'Payment details changed. Reopen the invoice.',
    ),
    denied: t('Нет доступа к возврату этого платежа.', 'You cannot refund this payment.'),
    unavailable: t(
      'Не удалось проверить платёж. Запрос не отправлен.',
      'Could not check the payment. No request was sent.',
    ),
    unknown: t(
      'Результат пока неизвестен. Сначала проверьте статус.',
      'The outcome is unknown. Check the status first.',
    ),
    retry: t(
      'Возврат пока не зарегистрирован. Можно повторить запрос.',
      'No refund is recorded yet. You can retry the request.',
    ),
    noKey: t(
      'Для возврата нужен доступ к хранилищу браузера.',
      'Refunds require access to browser storage.',
    ),
  }

  function back() {
    if (active.current) return
    setConfirming(false)
    if (step !== 'unknown') setStep('confirm')
  }

  function update(current: SalesPayment) {
    setConfirming(false)
    setStep('confirm')
    onUpdated(current)
  }

  async function submit() {
    if (
      !confirming ||
      active.current ||
      busy ||
      blocked ||
      payment.status !== 'succeeded' ||
      payment.refundStatus
    )
      return
    const controller = new AbortController()
    active.current = controller
    const { signal } = controller
    const paymentId = payment.id
    const options = () => ({
      signal: AbortSignal.any([signal, AbortSignal.timeout(15000)]),
      cache: 'no-store' as const,
    })

    async function check() {
      setStep('checking')
      const current = await salesApi.getSalesPayment({ paymentId }, options())
      if (signal.aborted) return false
      if (!samePayment(current, payment)) {
        setStep('changed')
        return false
      }
      if (current.refundStatus || current.status !== 'succeeded') {
        update(current)
        return false
      }
      return true
    }

    let sent = false
    try {
      if (!(await check()) || signal.aborted) return
      if (verifyOnly) {
        setStep(step === 'unknown' ? 'retry' : 'confirm')
        return
      }
      let idempotencyKey: string
      try {
        idempotencyKey = requestKey(paymentId)
      } catch {
        setStep('noKey')
        return
      }
      sent = true
      setStep('sending')
      try {
        const result = await salesApi.refundSalesPayment({ paymentId, idempotencyKey }, options())
        if (!result?.id || !result.status) throw new Error('Missing refund status')
        if (!signal.aborted) update({ ...payment, refundStatus: result.status })
      } catch (cause) {
        if (cause instanceof ResponseError && [401, 403].includes(cause.response.status))
          throw cause
        if (!signal.aborted && (await check())) setStep('retry')
      }
    } catch (cause) {
      if (signal.aborted) return
      if (cause instanceof ResponseError && [401, 403].includes(cause.response.status)) {
        setStep('denied')
      } else {
        setStep(sent || step === 'unknown' ? 'unknown' : 'unavailable')
      }
    } finally {
      active.current = null
    }
  }

  return {
    confirming,
    busy,
    blocked,
    verifyOnly,
    message: messages[step],
    begin: () => setConfirming(true),
    back,
    submit,
  }
}

export function RefundActions({
  review,
  money,
}: {
  review: ReturnType<typeof useRefund>
  money: string
}) {
  const { t } = useLocale()
  if (!review.confirming) {
    return (
      <footer>
        <button type="button" onClick={review.begin}>
          {t('Вернуть деньги', 'Issue refund')}
        </button>
      </footer>
    )
  }
  return (
    <footer className={s.actions}>
      <button type="button" autoFocus disabled={review.busy} onClick={review.back}>
        {t('Назад', 'Back')}
      </button>
      {!review.blocked && (
        <button
          type="button"
          className={review.verifyOnly ? undefined : s.danger}
          disabled={review.busy}
          onClick={() => void review.submit()}
        >
          {review.verifyOnly
            ? t('Проверить статус', 'Check status')
            : t('Вернуть', 'Refund') + ' ' + money}
        </button>
      )}
    </footer>
  )
}
