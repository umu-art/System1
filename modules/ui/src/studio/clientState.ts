import type { ServiceClientDto, ServiceClientPageDto } from 's1-ui-api'

function sameAccount(a: ServiceClientDto, b: ServiceClientDto) {
  return a.serviceId === b.serviceId && a.clientId === b.clientId
}

export function matchesBlockResult(
  account: ServiceClientDto,
  updated: ServiceClientDto,
  blocked: boolean,
) {
  return sameAccount(account, updated) && updated.blocked === blocked
}

export function replaceAccount(page: ServiceClientPageDto, updated: ServiceClientDto) {
  const index = page.items.findIndex((account) => sameAccount(account, updated))
  if (index === -1) return page
  const items = page.items.slice()
  items[index] = updated
  return { ...page, items }
}
