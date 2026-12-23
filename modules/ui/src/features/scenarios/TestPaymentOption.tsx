import { useQuery } from '@tanstack/react-query'
import { salesConnection } from '@/lib/use-sales'
import { salesApi } from '@/lib/api'

export function TestPaymentOption({ serviceId, checked, onChange, disabled }: {
  serviceId: string
  checked: boolean
  onChange: (value: boolean) => void
  disabled: boolean
}) {
  const shop = useQuery(salesConnection(salesApi, serviceId, true))

  return (
    <label className="flex items-start gap-3 rounded-xl border border-border p-3 text-sm">
      <input type="checkbox" className="mt-1" checked={checked}
        disabled={disabled || (!checked && !shop.data?.test)}
        onChange={event => onChange(event.target.checked)} />
      <span>
        Тестовая касса ЮKassa{shop.data?.test && ` · ${shop.data.shopId}`}
        <span className="mt-1 block text-xs text-muted">
          {shop.isPending ? 'Проверяем подключение…'
            : shop.isError ? 'Не удалось проверить тестовую кассу. Повторите открытие формы.'
            : !shop.data?.test ? 'Подключите тестовую кассу в разделе «Оплата» сервиса.'
            : 'Только для этого запуска. Деньги не спишутся. Сообщения и остальные действия сценария будут реальными.'}
        </span>
      </span>
    </label>
  )
}
