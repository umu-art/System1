import { createContext, useLayoutEffect, useState } from 'react'
import { currentPath, navigate } from '@/lib/router'
import { isStudioPath, legacyTab, readRoute } from './routes'

type Version = 'legacy' | 'studio'
type Preference = 'version' | 'locale'

export const OpenStudioContext = createContext<(() => void) | null>(null)

export function readPreference(ownerId: string, preference: Preference) {
  try {
    return localStorage.getItem(`s1-ui-${preference}:${ownerId}`)
  } catch {
    return null
  }
}

export function savePreference(ownerId: string, preference: Preference, value: string) {
  try {
    localStorage.setItem(`s1-ui-${preference}:${ownerId}`, value)
  } catch {
    // При недоступном хранилище выбор действует до перезагрузки.
  }
}

function requestedVersion(): Version | null {
  const ui = new URLSearchParams(window.location.search).get('ui')
  return ui === 'studio' || ui === 'legacy' ? ui : null
}

export function useDashboardVersion(ownerId: string) {
  const [preferred, setPreferred] = useState<Version>(() =>
    readPreference(ownerId, 'version') === 'studio' ? 'studio' : 'legacy',
  )
  const inStudio = isStudioPath(window.location.pathname)
  const requested = inStudio ? null : requestedVersion()
  const version = inStudio ? 'studio' : (requested ?? preferred)

  useLayoutEffect(() => {
    if (!requested) return
    savePreference(ownerId, 'version', requested)
    setPreferred(requested)
    if (requested === 'legacy') {
      const url = new URL(window.location.href)
      url.searchParams.delete('ui')
      navigate(url.pathname + url.search + url.hash, { replace: true })
    }
  }, [ownerId, requested])

  function switchTo(next: Version) {
    savePreference(ownerId, 'version', next)
    setPreferred(next)
    // The legacy tab switcher writes a fragment with replaceState.
    const section = readRoute(currentPath())?.section ?? 'dialogs'
    // Stay on the matching section. Legacy has no URL for individual objects.
    navigate('/dashboard#' + legacyTab[section], { replace: true })
  }
  return { version, switchTo }
}
