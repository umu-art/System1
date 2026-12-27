import { ResponseError } from 's1-ui-api'

const UNAUTHORIZED_EVENT = 's1-unauthorized'

export function reportUnauthorized() {
  window.dispatchEvent(new Event(UNAUTHORIZED_EVENT))
}

export function onUnauthorized(listener: () => void) {
  window.addEventListener(UNAUTHORIZED_EVENT, listener)
  return () => window.removeEventListener(UNAUTHORIZED_EVENT, listener)
}

export async function fetchReportingUnauthorized(input: RequestInfo | URL, init?: RequestInit) {
  const response = await window.fetch(input, init)
  if (response.status === 401) reportUnauthorized()
  return response
}

export async function isSessionExpired(getMe: () => Promise<unknown>) {
  try {
    await getMe()
    return false
  } catch (err) {
    return err instanceof ResponseError && err.response.status === 401
  }
}
