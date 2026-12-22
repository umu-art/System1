import type { DialogDto, ServiceClientDto } from 's1-ui-api'

export function matchesDialog(
  row: DialogDto,
  serviceId: string,
  clientId?: string,
  status?: DialogDto['status'],
) {
  return (
    row.serviceId === serviceId &&
    (!clientId || row.clientIds.includes(clientId)) &&
    (!status || row.status === status)
  )
}

// Selecting a different recipient implicitly can send a reply to the wrong person.
export function selectedDialog(visible: DialogDto[], id?: string) {
  return visible.find((row) => row.id === id)
}

export function replyRestriction(dialog: DialogDto, account?: ServiceClientDto) {
  if (dialog.status === 'client_blocked_bot') return 'bot'
  if (
    dialog.type !== 'private' ||
    !account ||
    dialog.clientIds.length !== 1 ||
    dialog.clientIds[0] !== account.clientId ||
    account.serviceId !== dialog.serviceId
  )
    return 'recipient'
  if (account.blocked) return 'blocked'
  if (account.restricted) return 'restricted'
}
