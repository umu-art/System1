import { useSyncExternalStore } from 'react'

const NAVIGATE_EVENT = 's1-navigate'

function subscribe(onChange: () => void) {
  window.addEventListener('popstate', onChange)
  window.addEventListener('hashchange', onChange)
  window.addEventListener(NAVIGATE_EVENT, onChange)
  return () => {
    window.removeEventListener('popstate', onChange)
    window.removeEventListener('hashchange', onChange)
    window.removeEventListener(NAVIGATE_EVENT, onChange)
  }
}

export function usePathname(): string {
  return useSyncExternalStore(subscribe, () => window.location.pathname)
}

export function currentPath() {
  return window.location.pathname + window.location.search + window.location.hash
}

export function useRoutePath(): string {
  return useSyncExternalStore(subscribe, currentPath)
}

export function navigate(path: string, opts?: { replace?: boolean }) {
  if (path === currentPath()) return
  if (opts?.replace) {
    window.history.replaceState(null, '', path)
  } else {
    window.history.pushState(null, '', path)
  }
  window.dispatchEvent(new Event(NAVIGATE_EVENT))
}
