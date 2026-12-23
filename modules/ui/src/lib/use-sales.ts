import { queryOptions, useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { ResponseError, type SalesApi, type SalesPayment, type WorkflowRunDto } from 's1-ui-api'
import { isTrialPayment, testInvoiceForRun } from './sales'

export function salesConnection(api: SalesApi, serviceId: string, test: boolean) {
  return queryOptions({
    queryKey: test ? ['sales-connection', serviceId, 'test'] : ['sales-connection', serviceId],
    retry: false,
    queryFn: async ({ signal }) => {
      try {
        const shop = await api.getSalesConnection(
          { serviceId, test: test || undefined },
          { signal },
        )
        if (test && !shop.test) throw new Error('Expected a test shop')
        return shop
      } catch (error) {
        if (error instanceof ResponseError && error.response.status === 404) return null
        throw error
      }
    },
  })
}

export function useTestInvoice(
  api: SalesApi,
  serviceId: string,
  run: WorkflowRunDto | undefined,
  open: boolean,
) {
  const paymentId =
    run?.testPayments && run.status === 'waiting_payment' ? run.testPaymentId : undefined
  const payment = useQuery({
    queryKey: ['sales-test-payment', serviceId, run?.runId, paymentId],
    enabled: open && !!paymentId,
    queryFn: ({ signal }) => api.getSalesPayment({ paymentId: paymentId! }, { signal }),
    refetchInterval: ({ state }) =>
      !state.error && state.data?.status === 'creating' ? 4000 : false,
    retry: false,
    gcTime: 0,
  })
  const invoice = payment.isSuccess
    ? testInvoiceForRun(payment.data, serviceId, run?.runId, paymentId)
    : undefined
  return { paymentId, payment, invoice }
}

export function useTrialPayment(api: SalesApi, serviceId: string) {
  const [key, setKey] = useState(() => crypto.randomUUID())
  const [payment, setPayment] = useState<SalesPayment>()
  const [busy, setBusy] = useState(false)
  const pending = payment?.status === 'pending' || payment?.status === 'creating'

  async function check() {
    if (busy) return
    setBusy(true)
    try {
      const result =
        pending && payment
          ? await api.getSalesPayment({ paymentId: payment.id })
          : await api.createSalesTestPayment({ serviceId, idempotencyKey: key })
      if (!isTrialPayment(result, serviceId, pending ? payment?.id : undefined)) {
        throw new Error('Unexpected trial payment')
      }
      setPayment(result)
      if (result.status === 'succeeded' || result.status === 'canceled') setKey(crypto.randomUUID())
    } finally {
      setBusy(false)
    }
  }

  return { check, busy, pending, payment }
}

export function pendingDeliveries(api: SalesApi, serviceId: string, test: boolean, offset: number) {
  return queryOptions({
    queryKey: ['sales-deliveries', serviceId, test, offset],
    queryFn: async ({ signal }) => {
      const page = await api.listSalesPayments(
        { serviceId, test: test || undefined, deliveryPending: true, offset },
        { signal },
      )
      if (
        page.some(
          (payment) => payment.serviceId !== serviceId || !!payment.test !== test || !payment.runId,
        )
      ) {
        throw new Error('Unexpected delivery queue')
      }
      return page
    },
    retry: false,
  })
}
