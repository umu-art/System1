import type { SalesConnectionSettings, SalesPayment } from 's1-ui-api'

export function validReturnUrl(value: string) {
  if (!value.trim()) return true
  try {
    const url = new URL(value.trim())
    return (
      /^https:\/\/[^/\\\s]/i.test(value.trim()) && !!url.hostname && !url.username && !url.password
    )
  } catch {
    return false
  }
}

export function shopSettings(
  shopId: string,
  secretKey: string,
  returnUrl: string,
  test: boolean,
): SalesConnectionSettings {
  return {
    shopId: shopId.trim(),
    secretKey,
    returnUrl: returnUrl.trim() || undefined,
    test: test || undefined,
  }
}

export function isTrialPayment(payment: SalesPayment, serviceId: string, expectedId?: string) {
  return (
    payment.test === true &&
    !payment.runId &&
    payment.serviceId === serviceId &&
    !!payment.id &&
    (!expectedId || payment.id === expectedId) &&
    (!payment.paymentUrl || validReturnUrl(payment.paymentUrl))
  )
}

export function testInvoiceForRun(
  payment: SalesPayment | undefined,
  serviceId: string,
  runId?: string,
  paymentId?: string,
) {
  if (
    !payment?.test ||
    !runId ||
    !paymentId ||
    payment.serviceId !== serviceId ||
    payment.runId !== runId ||
    payment.id !== paymentId
  )
    return
  if (
    payment.status !== 'pending' ||
    !payment.paymentUrl?.trim() ||
    !validReturnUrl(payment.paymentUrl)
  )
    return
  return payment
}
