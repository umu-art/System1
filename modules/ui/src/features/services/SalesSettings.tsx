import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useState, type FormEvent } from 'react'
import { ResponseError } from 's1-ui-api'
import { toast } from 'sonner'
import { Button, CopyChip, Input, Label } from '@/components/ui'
import { salesApi } from '@/lib/api'

export function SalesSettings({ serviceId }: { serviceId: string }) {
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
  if (connection.isError) return <Button onClick={() => connection.refetch()}>Повторить загрузку</Button>
  const shop = connection.data
  return (
    <form key={shop?.connectionId ?? 'new'} onSubmit={save} className="space-y-4">
      {shop && <div className="space-y-2 text-sm">
        <p>{shop.test ? 'Тестовый' : 'Рабочий'} магазин · {shop.shopId}</p>
        <Label>Адрес для уведомлений в кабинете ЮKassa</Label>
        <CopyChip value={window.location.origin + '/webhooks/yookassa/' + shop.connectionId} full />
      </div>}
      <Label htmlFor="sales-shop">Идентификатор магазина (shopId)</Label>
      <Input name="shopId" id="sales-shop" required defaultValue={shop?.shopId} />
      <Label htmlFor="sales-key">Секретный ключ ЮKassa</Label>
      <Input name="secretKey" id="sales-key" type="password" autoComplete="new-password" required />
      <Label htmlFor="sales-return">Куда вернуть покупателя после оплаты</Label>
      <Input name="returnUrl" id="sales-return" type="url" pattern="https://.+" required defaultValue={shop?.returnUrl} placeholder="https://example.ru/order" />
      <Button type="submit" disabled={saving}>{saving ? 'Проверяем магазин…' : 'Сохранить подключение'}</Button>
    </form>
  )
}
