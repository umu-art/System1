import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useId, useState, type FormEvent } from 'react'
import { ResponseError } from 's1-ui-api'
import { toast } from 'sonner'
import { Button, CopyChip, Input, Label } from '@/components/ui'
import { salesApi } from '@/lib/api'
import { shopSettings } from '@/lib/sales'
import { pendingDeliveries, salesConnection, useTrialPayment } from '@/lib/use-sales'

export function SalesSettings({
  serviceId, inChat = false, disabled = false, testOnly = false,
}: {
  serviceId: string
  inChat?: boolean
  testOnly?: boolean
  disabled?: boolean
}) {
  const fieldId = useId()
  const client = useQueryClient()
  const options = salesConnection(salesApi, serviceId, testOnly)
  const [saving, setSaving] = useState(false)
  const connection = useQuery(options)

  async function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (saving || disabled) return
    const form = event.currentTarget
    const data = new FormData(form)
    setSaving(true)
    try {
      const result = await salesApi.connectSalesShop({
        serviceId,
        salesConnectionSettings: shopSettings(
          String(data.get('shopId')), String(data.get('secretKey')), String(data.get('returnUrl')), testOnly,
        ),
      })
      form.reset()
      client.setQueryData(options.queryKey, result)
      if (testOnly) void client.invalidateQueries({ queryKey: ['sales-connection', serviceId], exact: true })
      toast.success('Магазин ЮKassa подключён')
    } catch {
      toast.error('Не удалось сохранить подключение ЮKassa')
    } finally {
      setSaving(false)
    }
  }

  if (connection.isPending) return <p>Загрузка подключения…</p>
  if (connection.isError) return <Button disabled={disabled} onClick={() => connection.refetch()}>Повторить загрузку</Button>
  const shop = connection.data
  const form = (
    <form key={shop?.id ?? 'new'} onSubmit={save}>
      <fieldset disabled={disabled || saving} className="min-w-0 space-y-4">
        {shop && <div className="space-y-2 text-sm">
          <p>{shop.test ? 'Тестовый' : 'Рабочий'} магазин · {shop.shopId}</p>
          <Label>Адрес для уведомлений в кабинете ЮKassa</Label>
          <CopyChip value={window.location.origin + '/api/sales/webhooks/yookassa/' + shop.id} full={!inChat} />
        </div>}
        <Label htmlFor={fieldId + '-shop'}>Идентификатор магазина (shopId)</Label>
        <Input name="shopId" id={fieldId + '-shop'} required defaultValue={shop?.shopId} />
        <Label htmlFor={fieldId + '-key'}>Секретный ключ ЮKassa</Label>
        <Input name="secretKey" id={fieldId + '-key'} type="password" autoComplete="new-password" required />
        <Label htmlFor={fieldId + '-return'}>Куда вернуть покупателя после оплаты</Label>
        <Input name="returnUrl" id={fieldId + '-return'} type="url" pattern="https://.+" defaultValue={shop?.returnUrl} placeholder="Необязательно" />
        <p className="text-xs text-muted">Без адреса покупатель вернётся в исходный бот Telegram. Для других каналов появится сообщение «Окно можно закрыть».</p>
        <Button type="submit" disabled={disabled || saving}>{saving ? 'Проверяем магазин…' : 'Сохранить подключение'}</Button>
      </fieldset>
    </form>
  )
  if (!inChat) return (
    <div className="space-y-6">
      {form}
      {shop?.test && <TrialPayment key={shop.id} serviceId={serviceId} disabled={disabled || saving} />}
      {!testOnly && !shop?.test && (
        <details className="space-y-3">
          <summary className="cursor-pointer text-sm font-medium">Тестовая касса</summary>
          <p className="text-xs text-muted">Выберите эту кассу при запуске из «Сценариев» или «Диалогов». Обычные заказы продолжат поступать в рабочую кассу.</p>
          <SalesSettings serviceId={serviceId} disabled={disabled} testOnly />
        </details>
      )}
      {shop && <PendingDeliveries serviceId={serviceId} disabled={disabled} test={!!shop.test} />}
    </div>
  )
  if (!shop) return form
  return (
    <details className="space-y-3">
      <summary className="cursor-pointer text-xs">Магазин подключён · {shop.shopId}</summary>
      {form}
    </details>
  )
}

function TrialPayment({ serviceId, disabled }: { serviceId: string, disabled: boolean }) {
  const { check, busy, pending, payment } = useTrialPayment(salesApi, serviceId)

  return (
    <div className="space-y-2 rounded-lg border border-border p-3 text-sm">
      <p>Проверка на 1 тестовый рубль. Деньги не списываются, заказ не создаётся.</p>
      {payment?.status === 'succeeded' && <p role="status">Пробная оплата прошла.</p>}
      {payment?.status === 'canceled' && <p role="status">Пробный платёж отменён.</p>}
      {pending && <p role="status">Ожидаем подтверждение ЮKassa.</p>}
      {pending && payment?.paymentUrl && (
        <a className="block underline" target="_blank" rel="noopener noreferrer" href={payment.paymentUrl}>Открыть тестовую оплату</a>
      )}
      <Button type="button" size="sm" variant="secondary" disabled={disabled || busy}
        onClick={() => void check().catch(() => toast.error('Не удалось проверить пробный платёж. Повторите попытку.'))}>
        {busy ? 'Проверяем…' : pending ? 'Обновить статус' : 'Создать пробный платёж'}
      </Button>
    </div>
  )
}

function PendingDeliveries({ serviceId, disabled, test }: { serviceId: string, disabled: boolean, test: boolean }) {
  const [offset, setOffset] = useState(0)
  const [retrying, setRetrying] = useState<string | null>(null)
  const queue = useQuery(pendingDeliveries(salesApi, serviceId, test, offset))

  async function retry(paymentId: string) {
    if (disabled || retrying) return
    setRetrying(paymentId)
    try {
      await salesApi.retrySalesPayment({ serviceId, paymentId })
      toast.success('Событие поставлено в очередь. Повторного списания не будет.')
    } catch (error) {
      toast.error(error instanceof ResponseError && error.response.status === 409
        ? 'Состояние платежа изменилось. Проверьте обновлённый список.'
        : 'Не удалось возобновить доставку события.')
    } finally {
      await queue.refetch()
      setRetrying(null)
    }
  }

  return (
    <section className="space-y-3 border-t border-border pt-4 text-sm">
      <div className="flex items-center justify-between gap-2">
        <h3 className="font-medium">{test ? 'Тестовые платежи' : 'Платежи'} без подтверждения сценария</h3>
        <Button size="sm" variant="secondary" disabled={queue.isFetching || !!retrying} onClick={() => queue.refetch()}>Обновить</Button>
      </div>
      <p className="text-xs text-muted">Движок ещё не подтвердил получение статуса оплаты или возврата. Повтор доступен после остановки автоматических попыток.</p>
      {queue.isPending && <p>Проверяем платежи…</p>}
      {queue.isError && <p role="alert">Не удалось загрузить платежи.</p>}
      {queue.isSuccess && !queue.data.length && <p>{offset ? 'На этой странице больше нет платежей.' : 'Все события оплаты переданы.'}</p>}
      {queue.data?.map(payment => (
        <div key={payment.id} className="space-y-2 rounded-lg border border-border p-3">
          <div className="flex flex-wrap items-baseline justify-between gap-1">
            <strong className="tabular-nums">{payment.amount.value} {payment.amount.currency}</strong>
            <time className="text-xs text-muted" dateTime={payment.createdAt}>{new Date(payment.createdAt).toLocaleString('ru-RU')}</time>
          </div>
          <div className="flex flex-wrap items-center gap-2 text-xs">
            Платёж <CopyChip value={payment.id} /> {payment.runId && <>Запуск <CopyChip value={payment.runId} /></>}
          </div>
          {payment.retryAvailable
            ? <Button size="sm" disabled={disabled || !!retrying} onClick={() => retry(payment.id)}>
              {retrying === payment.id ? 'Отправляем…'
                : payment.refundStatus === 'succeeded' ? 'Передать статус возврата'
                : payment.refundStatus === 'pending' ? 'Повторить сверку возврата' : 'Возобновить доставку'}
            </Button>
            : <p className="text-xs text-muted">{payment.refundStatus === 'succeeded' ? 'Деньги возвращены' :
              payment.refundStatus && payment.refundStatus !== 'canceled' ? 'Оформляется возврат' : 'Ожидает обработки'}</p>}
        </div>
      ))}
      {(offset > 0 || queue.data?.length === 100) && (
        <div className="flex gap-2">
          <Button size="sm" variant="secondary" disabled={!offset || !!retrying} onClick={() => setOffset(offset - 100)}>Назад</Button>
          <Button size="sm" variant="secondary" disabled={queue.data?.length !== 100 || !!retrying} onClick={() => setOffset(offset + 100)}>Далее</Button>
        </div>
      )}
    </section>
  )
}
