export type SettingsTab = 'channels' | 'payments' | 'keys'
export type DialogRoute = {
  section: 'dialogs'
  dialogId?: string
  clientId?: string
  blocked?: boolean
}
export type Destination =
  | DialogRoute
  | { section: 'audience' }
  | { section: 'scenarios'; workflowId?: string }
  | { section: 'settings'; tab?: SettingsTab }

export type StudioRoute = Destination & { serviceId?: string }
export const sections = ['dialogs', 'audience', 'scenarios', 'settings'] as const
export const legacyTab = {
  dialogs: 'dialogs',
  audience: 'clients',
  scenarios: 'scenarios',
  settings: 'channels',
} as const

// IDs are UUIDs in the published contracts. Display names, phone numbers,
// commands, search text and unsent message bodies do not belong in a URL.
const uuid = /^[0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12}$/i
// 16 bytes leave just two significant bits in the last Base64URL character.
const compact = /^[A-Za-z0-9_-]{21}[AQgw]$/

function urlId(value: string) {
  if (!uuid.test(value)) throw new Error('Expected a UUID for a Studio link')
  const bytes = value
    .replaceAll('-', '')
    .replace(/../g, (pair) => String.fromCharCode(parseInt(pair, 16)))
  return btoa(bytes).slice(0, -2).replaceAll('+', '-').replaceAll('/', '_')
}

function readId(value: string) {
  if (uuid.test(value)) return value.toLowerCase()
  if (!compact.test(value)) return null
  const bytes = atob(value.replaceAll('-', '+').replaceAll('_', '/') + '==')
  const hex = Array.from(bytes, (byte) => byte.charCodeAt(0).toString(16).padStart(2, '0')).join('')
  return [
    hex.slice(0, 8),
    hex.slice(8, 12),
    hex.slice(12, 16),
    hex.slice(16, 20),
    hex.slice(20),
  ].join('-')
}

export function isStudioPath(pathname: string) {
  return pathname === '/app' || pathname.startsWith('/app/')
}

export function studioPath(serviceId: string, route: Destination) {
  const section = route.section === 'scenarios' ? 'workflows' : route.section
  const base = '/app/' + urlId(serviceId) + '/' + section
  switch (route.section) {
    case 'dialogs': {
      const params = new URLSearchParams()
      if (route.clientId) params.set('client', urlId(route.clientId))
      if (route.blocked) params.set('blocked', '1')
      return (
        base +
        (route.dialogId ? '/' + urlId(route.dialogId) : '') +
        (params.size ? '?' + params.toString() : '')
      )
    }
    case 'scenarios':
      return base + (route.workflowId ? '/' + urlId(route.workflowId) : '')
    case 'settings':
      return base + '/' + (route.tab ?? 'channels')
    case 'audience':
      return base
  }
}

// An invalid link must never select a fallback recipient.
export function readRoute(path: string): StudioRoute | null {
  const [target, hash] = path.split('#')
  const [pathname, search] = target.split('?')
  if (pathname === '/dashboard') {
    return { section: sections.find((s) => legacyTab[s] === hash) ?? 'dialogs' }
  }
  if (!isStudioPath(pathname)) return null
  const parts = pathname.replace(/\/$/, '').split('/').slice(2)
  if (!parts.length) return { section: 'dialogs' }
  const [service, section = 'dialogs', item] = parts
  if (service === 'workflows' && parts.length === 2) {
    const workflowId = readId(section)
    return workflowId ? { section: 'scenarios', workflowId } : null
  }
  const serviceId = readId(service)
  if (parts.length > 3 || !serviceId) return null
  switch (section) {
    case 'audience':
      return item === undefined ? { serviceId, section } : null
    case 'settings':
      return item === undefined || item === 'channels' || item === 'payments' || item === 'keys'
        ? { serviceId, section, tab: item ?? 'channels' }
        : null
    case 'workflows':
    case 'scenarios': {
      if (item === undefined) return { serviceId, section: 'scenarios' }
      const workflowId = readId(item)
      return workflowId ? { serviceId, section: 'scenarios', workflowId } : null
    }
    case 'dialogs': {
      const params = new URLSearchParams(search)
      const client = params.get('client')
      const blocked = params.get('blocked')
      const dialogId = item === undefined ? undefined : readId(item)
      const clientId = client === null ? undefined : readId(client)
      if (
        dialogId === null ||
        clientId === null ||
        (blocked !== null && blocked !== '1') ||
        params.getAll('client').length > 1 ||
        params.getAll('blocked').length > 1
      )
        return null
      return {
        serviceId,
        section,
        ...(dialogId && { dialogId }),
        ...(clientId && { clientId }),
        ...(blocked && { blocked: true }),
      }
    }
    default:
      return null
  }
}

// Keep only explicitly supported internal destinations across login, including
// OAuth's full page reload. Never accept a return URL supplied by a query string.
export function returnPath(path: string) {
  if (path === '/dashboard' || path.startsWith('/dashboard?') || path.startsWith('/dashboard#')) {
    const [target, fragment] = path.split('#')
    const ui = new URLSearchParams(target.split('?')[1]).get('ui')
    const hash = [
      'owners',
      'services',
      'blocks',
      'channels',
      'clients',
      'dialogs',
      'scenarios',
      'copilot',
    ].includes(fragment)
      ? '#' + fragment
      : ''
    return '/dashboard' + (ui === 'studio' || ui === 'legacy' ? '?ui=' + ui : '') + hash
  }
  const route = readRoute(path)
  if (!route) return null
  if (route.serviceId) return studioPath(route.serviceId, route)
  if (route.section === 'scenarios' && route.workflowId) {
    return '/app/workflows/' + urlId(route.workflowId)
  }
  return '/app'
}

// Preserve an invalid Studio link as an error, without storing any input from it.
const invalidLink = '/app/invalid-link'

export function loginTargetFor(path: string) {
  return returnPath(path) ?? (isStudioPath(path) ? invalidLink : null)
}

// OAuth returns to /dashboard even when the user started from a Studio link.
export function postLoginPath(target: string | null, preferredVersion: string | null) {
  if (target === invalidLink) return invalidLink
  const destination = target && returnPath(target)
  if (destination && destination !== '/dashboard') return destination
  return preferredVersion === 'studio' ? '/app' : '/dashboard'
}
