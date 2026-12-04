import { useQueryClient } from '@tanstack/react-query'
import { Loader2 } from 'lucide-react'
import { ResponseError, type OwnerDto } from 's1-ui-api'
import { useState, type FormEvent } from 'react'
import { System1Logo } from '@/components/s1/System1Logo'
import { Button, Card, Input, Label } from '@/components/ui'
import { authApi } from '@/lib/api'
import { useLogout } from '@/lib/auth'
import { queryKeys } from '@/lib/query-keys'

// ProfileSetupPage просит владельца без имени или фамилии заполнить их, без этого в кабинет не пускает.
export function ProfileSetupPage({ me }: { me: OwnerDto }) {
  const queryClient = useQueryClient()
  const logout = useLogout()
  const [firstName, setFirstName] = useState(me.firstName ?? '')
  const [lastName, setLastName] = useState(me.lastName ?? '')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const onSubmit = async (e: FormEvent) => {
    e.preventDefault()
    setBusy(true)
    setError(null)
    try {
      const owner = await authApi.updateMe({
        updateMeRequest: { firstName: firstName.trim(), lastName: lastName.trim() },
      })
      queryClient.setQueryData(queryKeys.me(), owner)
    } catch (err) {
      if (err instanceof ResponseError && err.response.status === 401) {
        await logout()
        return
      }
      setError('Не удалось сохранить, попробуйте ещё раз')
      setBusy(false)
    }
  }

  return (
    <div className="flex min-h-screen w-screen items-center justify-center bg-background px-4 text-foreground">
      <Card className="w-full max-w-sm p-6">
        <div className="mb-6 flex flex-col items-center gap-3">
          <System1Logo height={26} />
          <h1 className="text-sm font-semibold tracking-tight">Как вас зовут?</h1>
        </div>

        <form onSubmit={onSubmit} className="space-y-4">
          <div className="space-y-1.5">
            <Label htmlFor="setup-first-name">Имя</Label>
            <Input
              id="setup-first-name"
              required
              autoFocus
              autoComplete="given-name"
              maxLength={255}
              value={firstName}
              onChange={(e) => setFirstName(e.target.value)}
              placeholder="Иван"
            />
          </div>
          <div className="space-y-1.5">
            <Label htmlFor="setup-last-name">Фамилия</Label>
            <Input
              id="setup-last-name"
              required
              autoComplete="family-name"
              maxLength={255}
              value={lastName}
              onChange={(e) => setLastName(e.target.value)}
              placeholder="Петров"
            />
          </div>
          <Button
            type="submit"
            className="w-full"
            disabled={busy || !firstName.trim() || !lastName.trim()}
          >
            {busy && <Loader2 className="h-4 w-4 animate-spin" />}
            Продолжить
          </Button>
          <div className="flex items-center justify-between gap-2 text-xs">
            <span className="truncate text-muted">{me.email}</span>
            <button
              type="button"
              disabled={busy}
              onClick={() => {
                setBusy(true)
                void logout()
              }}
              className="shrink-0 text-muted transition-colors hover:text-foreground disabled:opacity-40 cursor-pointer"
            >
              Выйти
            </button>
          </div>
        </form>

        {error && <p className="mt-4 text-center text-xs text-domain-danger">{error}</p>}
      </Card>
    </div>
  )
}
