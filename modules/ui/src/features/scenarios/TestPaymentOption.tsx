import { useQuery } from '@tanstack/react-query'
import { ResponseError } from 's1-ui-api'
import { salesApi } from '@/lib/api'

export function TestPaymentOption({ serviceId, checked, onChange, disabled }: {
  serviceId: string
  checked: boolean
  onChange: (value: boolean) => void
  disabled: boolean
}) {
  const shop = useQuery({
    queryKey: ['sales-connection', serviceId, 'test'],
    retry: false,
    queryFn: async () => {
      try {
        return await salesApi.getSalesConnection({ serviceId, test: true })
      } catch (error) {
        if (error instanceof ResponseError && error.response.status === 404) return null
        throw error
      }
    },
  })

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
            : !shop.data?.test ? 'Подключите тестовую кассу в настройках продаж сервиса.'
            : 'Только для этого запуска. Деньги не спишутся. Сообщения и остальные действия сценария будут реальными.'}
        </span>
      </span>
    </label>
  )
}
