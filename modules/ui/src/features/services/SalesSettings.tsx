import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useId, useState, type FormEvent } from 'react'
import { ResponseError } from 's1-ui-api'
import { toast } from 'sonner'
import { Button, CopyChip, Input, Label } from '@/components/ui'
import { salesApi } from '@/lib/api'

export function SalesSettings({
  serviceId, inChat = false, disabled = false,
}: {
  serviceId: string
  inChat?: boolean
  disabled?: boolean
}) {
  const fieldId = useId()
  const client = useQueryClient()
  const queryKey = ['sales-connection', serviceId]
  const [saving, setSaving] = useState(false)
  const connection = useQuery({
    queryKey,
    retry: false,
    queryFn: async () => {
      try {
        return await salesApi.getSalesConnection({ serviceId })
      } catch (error) {
        if (error instanceof ResponseError && error.response.status === 404) return null
        throw error
      }
    },
  })

  async function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (saving || disabled) return
    const form = event.currentTarget
    const data = new FormData(form)
    setSaving(true)
    try {
      const result = await salesApi.connectSalesShop({
        serviceId,
        salesConnectionSettings: {
          shopId: String(data.get('shopId')).trim(),
          secretKey: String(data.get('secretKey')),
          returnUrl: String(data.get('returnUrl')).trim(),
        },
      })
      form.reset()
      client.setQueryData(queryKey, result)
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
        <Input name="returnUrl" id={fieldId + '-return'} type="url" pattern="https://.+" required defaultValue={shop?.returnUrl} placeholder="https://example.ru/order" />
        <Button type="submit" disabled={disabled || saving}>{saving ? 'Проверяем магазин…' : 'Сохранить подключение'}</Button>
      </fieldset>
    </form>
  )
  if (!inChat || !shop) return form
  return (
    <details className="space-y-3">
      <summary className="cursor-pointer text-xs">Магазин подключён · {shop.shopId}</summary>
      {form}
    </details>
  )
}
