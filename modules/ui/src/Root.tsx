import { useQueryClient } from '@tanstack/react-query'
import { Loader2 } from 'lucide-react'
import {
  Component,
  lazy,
  Suspense,
  useEffect,
  useLayoutEffect,
  useRef,
  type ReactNode,
} from 'react'
import { Toaster } from 'sonner'
import type { OwnerDto } from 's1-ui-api'
import App from '@/App'
import { Button } from '@/components/ui'
import { AppStateProvider } from '@/lib/app-state'
import { useExpiredOwnerId, useMe } from '@/lib/auth'
import { useTheme } from '@/lib/theme'
import { navigate, useRoutePath } from '@/lib/router'
import { hasDrafts } from '@/studio/dialogs/drafts'
import { hasPendingChanges } from '@/studio/pendingChanges'
import { isStudioPath, loginTargetFor, postLoginPath } from '@/studio/routes'
import { LocaleProvider, useLocale } from '@/studio/locale'
import { OpenStudioContext, readPreference, useDashboardVersion } from '@/studio/version'

const LoginPage = lazy(() =>
  import('@/features/auth/LoginPage').then((m) => ({ default: m.LoginPage })),
)
const ProfileSetupPage = lazy(() =>
  import('@/features/auth/ProfileSetupPage').then((m) => ({ default: m.ProfileSetupPage })),
)
const StudioLoading = lazy(() => import('@/studio/StudioLoading'))
const Studio = lazy(() => import('@/studio/Studio'))

function StudioPlaceholder({ path }: { path: string }) {
  return (
    <Suspense fallback={<div className="h-dvh bg-white" />}>
      <StudioLoading path={path} />
    </Suspense>
  )
}

function FullScreenSpinner() {
  return (
    <div className="flex h-screen w-screen items-center justify-center bg-background text-muted">
      <Loader2 className="h-5 w-5 animate-spin" />
    </div>
  )
}

function Redirect({ to }: { to: string }) {
  useLayoutEffect(() => {
    navigate(to, { replace: true })
  }, [to])
  return <FullScreenSpinner />
}

function SessionError({ onRetry }: { onRetry: () => void }) {
  const { t } = useLocale()
  return (
    <div
      role="alert"
      className="flex min-h-dvh flex-col items-center justify-center gap-3 bg-background px-6 text-center text-sm text-secondary"
    >
      <span>{t('Не удалось проверить вход', 'Couldn’t check your sign-in status')}</span>
      <Button variant="outline" size="sm" onClick={onRetry}>
        {t('Повторить', 'Try again')}
      </Button>
    </div>
  )
}

function StudioUnavailable({ onLegacy }: { onLegacy: () => void }) {
  const { t } = useLocale()
  return (
    <div
      role="alert"
      className="flex h-screen flex-col items-center justify-center gap-4 bg-background text-sm text-foreground"
    >
      {t('Не удалось открыть новый интерфейс', 'Could not open the new interface')}
      <div className="flex flex-wrap justify-center gap-2">
        <Button variant="outline" onClick={onLegacy}>
          {t('Вернуться к прежнему интерфейсу', 'Return to the previous interface')}
        </Button>
        <Button onClick={() => window.location.reload()}>
          {t('Обновить страницу', 'Reload page')}
        </Button>
      </div>
    </div>
  )
}

class StudioBoundary extends Component<{ children: ReactNode; onLegacy: () => void }> {
  state = { failed: false }
  static getDerivedStateFromError() {
    return { failed: true }
  }
  render() {
    return this.state.failed ? (
      <StudioUnavailable onLegacy={this.props.onLegacy} />
    ) : (
      this.props.children
    )
  }
}

function LegacyToaster() {
  const { theme } = useTheme()
  return (
    <Toaster
      theme={theme}
      position="bottom-right"
      toastOptions={{
        className: 'border border-border bg-surface text-foreground font-sans text-xs',
      }}
    />
  )
}

function Dashboard({ owner, path }: { owner: OwnerDto; path: string }) {
  const { version, switchTo } = useDashboardVersion(owner.id)
  if (!owner.firstName || !owner.lastName) {
    return (
      <Suspense fallback={<FullScreenSpinner />}>
        <LocaleProvider ownerId={owner.id}>
          <ProfileSetupPage me={owner} />
        </LocaleProvider>
      </Suspense>
    )
  }

  if (version === 'studio') {
    const onLegacy = () => switchTo('legacy')
    return (
      <LocaleProvider ownerId={owner.id}>
        <StudioBoundary onLegacy={onLegacy}>
          <Suspense fallback={<StudioPlaceholder path={path} />}>
            <Studio onLegacy={onLegacy} path={path} />
          </Suspense>
        </StudioBoundary>
      </LocaleProvider>
    )
  }

  return (
    <OpenStudioContext.Provider value={() => switchTo('studio')}>
      <AppStateProvider>
        <App />
        <LegacyToaster />
      </AppStateProvider>
    </OpenStudioContext.Provider>
  )
}

const loginTarget = 's1-login-target'

function pendingTarget() {
  try {
    return sessionStorage.getItem(loginTarget)
  } catch {
    return null
  }
}

function useUnsavedWorkWarning(ownerId: string | undefined) {
  const queryClient = useQueryClient()
  useEffect(() => {
    if (!ownerId) return
    const warn = (event: BeforeUnloadEvent) => {
      if (!hasDrafts() && !hasPendingChanges(queryClient, ownerId)) return
      event.preventDefault()
      event.returnValue = true
    }
    window.addEventListener('beforeunload', warn)
    return () => window.removeEventListener('beforeunload', warn)
  }, [queryClient, ownerId])
}

export function Root() {
  const path = useRoutePath()
  const pathname = window.location.pathname
  const me = useMe()
  const expiredOwnerId = useExpiredOwnerId()
  const ownerChanged = !!me.data && !!expiredOwnerId && me.data.id !== expiredOwnerId
  useUnsavedWorkWarning(me.data === null ? expiredOwnerId : undefined)
  useEffect(() => {
    if (ownerChanged) window.location.reload()
  }, [ownerChanged])
  const pending = useRef<string | null>(null)
  const isWorkspace = pathname === '/dashboard' || isStudioPath(pathname)
  const isEntry = pathname === '/login' || path === '/' || path === '/dashboard'
  const resume =
    me.data && isEntry
      ? postLoginPath(pending.current ?? pendingTarget(), readPreference(me.data.id, 'version'))
      : null
  useLayoutEffect(() => {
    if (me.data === null && isWorkspace) {
      pending.current = loginTargetFor(path)
      try {
        if (pending.current) sessionStorage.setItem(loginTarget, pending.current)
        else sessionStorage.removeItem(loginTarget)
      } catch {
        /* In-memory fallback for sign-in by code. */
      }
    } else if (me.data) {
      pending.current = null
      try {
        sessionStorage.removeItem(loginTarget)
      } catch {
        /* Storage unavailable. */
      }
    }
  }, [path, me.data, isWorkspace])

  if (me.isPending) {
    if (!isStudioPath(pathname)) return <FullScreenSpinner />
    return (
      <LocaleProvider>
        <StudioPlaceholder path={path} />
      </LocaleProvider>
    )
  }

  if (me.isError) {
    return (
      <LocaleProvider>
        <SessionError onRetry={() => void me.refetch()} />
      </LocaleProvider>
    )
  }

  if (ownerChanged) return <FullScreenSpinner />

  if (resume && resume !== path) return <Redirect to={resume} />

  if (pathname === '/login') {
    return (
      <Suspense fallback={<FullScreenSpinner />}>
        <LocaleProvider>
          <LoginPage />
        </LocaleProvider>
      </Suspense>
    )
  }

  if (me.data === null && (isWorkspace || path === '/')) return <Redirect to="/login" />
  if (isWorkspace && me.data) {
    return <Dashboard key={me.data.id} owner={me.data} path={path} />
  }

  return <Redirect to={`/dashboard${window.location.hash}`} />
}
