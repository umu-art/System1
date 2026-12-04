import { Loader2 } from 'lucide-react'
import { lazy, Suspense, useEffect } from 'react'
import App from '@/App'
import { Button } from '@/components/ui'
import { AppStateProvider } from '@/lib/app-state'
import { useMe } from '@/lib/auth'
import { navigate, usePathname } from '@/lib/router'

const LoginPage = lazy(() =>
  import('@/features/auth/LoginPage').then((m) => ({ default: m.LoginPage })),
)
const ProfileSetupPage = lazy(() =>
  import('@/features/auth/ProfileSetupPage').then((m) => ({ default: m.ProfileSetupPage })),
)

function FullScreenSpinner() {
  return (
    <div className="flex h-screen w-screen items-center justify-center bg-background text-muted">
      <Loader2 className="h-5 w-5 animate-spin" />
    </div>
  )
}

function Redirect({ to }: { to: string }) {
  useEffect(() => {
    navigate(to, { replace: true })
  }, [to])
  return <FullScreenSpinner />
}

// Root на старте спрашивает /api/owners/me: без входа пускает только на /login, после входа — на /dashboard,
// а владельца без имени или фамилии сначала просит их заполнить.
export function Root() {
  const pathname = usePathname()
  const me = useMe()

  if (me.isPending) return <FullScreenSpinner />

  if (me.isError) {
    return (
      <div className="flex h-screen w-screen flex-col items-center justify-center gap-3 bg-background text-sm text-secondary">
        <span>Не удалось проверить вход</span>
        <Button variant="outline" size="sm" onClick={() => void me.refetch()}>
          Повторить
        </Button>
      </div>
    )
  }

  const loggedIn = me.data !== null

  if (pathname === '/login') {
    if (loggedIn) return <Redirect to="/dashboard" />
    return (
      <Suspense fallback={<FullScreenSpinner />}>
        <LoginPage />
      </Suspense>
    )
  }

  if (pathname === '/dashboard') {
    if (me.data === null) return <Redirect to="/login" />
    if (!me.data.firstName || !me.data.lastName) {
      return (
        <Suspense fallback={<FullScreenSpinner />}>
          <ProfileSetupPage me={me.data} />
        </Suspense>
      )
    }
    return (
      <AppStateProvider>
        <App />
      </AppStateProvider>
    )
  }

  return <Redirect to={`/dashboard${window.location.hash}`} />
}
