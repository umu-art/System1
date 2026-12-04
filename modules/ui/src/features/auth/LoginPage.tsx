import { useQueryClient } from '@tanstack/react-query'
import { ArrowLeft, Loader2 } from 'lucide-react'
import { ResponseError } from 's1-ui-api'
import { useState, type FormEvent } from 'react'
import { System1Logo } from '@/components/s1/System1Logo'
import { Button, Card, Input, Label } from '@/components/ui'
import { authApi } from '@/lib/api'
import { queryKeys } from '@/lib/query-keys'
import { navigate } from '@/lib/router'

// Причины, с которыми сервис возвращает на /login после неудачного входа через OAuth.
const OAUTH_ERRORS: Record<string, string> = {
  denied: 'Вход отменён',
  no_email: 'Сервис входа не передал email. Войдите по коду из письма',
  failed: 'Не удалось войти, попробуйте ещё раз',
}

function takeOAuthError(): string | null {
  const params = new URLSearchParams(window.location.search)
  const code = params.get('error')
  if (code === null) return null
  window.history.replaceState(null, '', window.location.pathname)
  return OAUTH_ERRORS[code] ?? OAUTH_ERRORS.failed
}

function statusOf(err: unknown): number | undefined {
  return err instanceof ResponseError ? err.response.status : undefined
}

export function LoginPage() {
  const queryClient = useQueryClient()
  const [step, setStep] = useState<'email' | 'code'>('email')
  const [email, setEmail] = useState('')
  const [code, setCode] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(takeOAuthError)
  const [notice, setNotice] = useState<string | null>(null)

  const sendCode = async (): Promise<boolean> => {
    setBusy(true)
    setError(null)
    setNotice(null)
    try {
      await authApi.sendCode({ sendCodeRequest: { email: email.trim() } })
      return true
    } catch (err) {
      const status = statusOf(err)
      if (status === 429) {
        setNotice('Код уже отправляли недавно. Проверьте почту или запросите новый чуть позже')
        return true
      }
      setError(status === 400 ? 'Проверьте email' : 'Не удалось отправить код, попробуйте ещё раз')
      return false
    } finally {
      setBusy(false)
    }
  }

  const onEmailSubmit = async (e: FormEvent) => {
    e.preventDefault()
    if (await sendCode()) {
      setCode('')
      setStep('code')
    }
  }

  const onCodeSubmit = async (e: FormEvent) => {
    e.preventDefault()
    setBusy(true)
    setError(null)
    setNotice(null)
    try {
      const owner = await authApi.login({ loginRequest: { email: email.trim(), code } })
      queryClient.setQueryData(queryKeys.me(), owner)
      navigate('/dashboard', { replace: true })
    } catch (err) {
      setError(statusOf(err) === 401 ? 'Код неверный или истёк' : 'Не удалось войти, попробуйте ещё раз')
      setBusy(false)
    }
  }

  return (
    <div className="flex min-h-screen w-screen items-center justify-center bg-background px-4 text-foreground">
      <Card className="w-full max-w-sm p-6">
        <div className="mb-6 flex flex-col items-center gap-3">
          <System1Logo height={26} />
          <h1 className="text-sm font-semibold tracking-tight">Вход в System1</h1>
        </div>

        {step === 'email' ? (
          <form onSubmit={onEmailSubmit} className="space-y-4">
            <div className="space-y-1.5">
              <Label htmlFor="login-email">Email</Label>
              <Input
                id="login-email"
                type="email"
                required
                autoFocus
                autoComplete="email"
                maxLength={255}
                value={email}
                onChange={(e) => setEmail(e.target.value)}
                placeholder="you@example.com"
              />
            </div>
            <Button type="submit" className="w-full" disabled={busy || !email.trim()}>
              {busy && <Loader2 className="h-4 w-4 animate-spin" />}
              Получить код
            </Button>

            <div className="flex items-center gap-3 text-[11px] uppercase tracking-wider text-muted">
              <span className="h-px flex-1 bg-border" />
              или
              <span className="h-px flex-1 bg-border" />
            </div>

            <a
              href="/api/owners/oauth/yandex"
              className="flex h-9 w-full items-center justify-center gap-2 rounded-lg border border-border-strong bg-surface/60 text-sm font-medium text-foreground transition-colors hover:bg-elevated"
            >
              <span className="flex h-5 w-5 items-center justify-center rounded-full bg-[#fc3f1d] text-[11px] font-bold text-white">
                Я
              </span>
              Войти с Яндекс ID
            </a>

            <a
              href="/api/owners/oauth/vk"
              className="flex h-9 w-full items-center justify-center gap-2 rounded-lg border border-border-strong bg-surface/60 text-sm font-medium text-foreground transition-colors hover:bg-elevated"
            >
              <span className="flex h-5 w-5 items-center justify-center rounded-md bg-[#0077ff] text-[9px] font-bold text-white">
                VK
              </span>
              Войти с VK ID
            </a>
          </form>
        ) : (
          <form onSubmit={onCodeSubmit} className="space-y-4">
            <p className="text-xs text-secondary">
              Отправили код на <span className="font-medium text-foreground">{email.trim()}</span>
            </p>
            <div className="space-y-1.5">
              <Label htmlFor="login-code">Код из письма</Label>
              <Input
                id="login-code"
                autoFocus
                inputMode="numeric"
                autoComplete="one-time-code"
                value={code}
                onChange={(e) => setCode(e.target.value.replace(/\D/g, '').slice(0, 6))}
                placeholder="000000"
                className="text-center font-mono text-lg tracking-[0.4em]"
              />
            </div>
            <Button type="submit" className="w-full" disabled={busy || code.length !== 6}>
              {busy && <Loader2 className="h-4 w-4 animate-spin" />}
              Войти
            </Button>
            <div className="flex items-center justify-between text-xs">
              <button
                type="button"
                onClick={() => {
                  setStep('email')
                  setError(null)
                  setNotice(null)
                }}
                className="inline-flex items-center gap-1 text-muted transition-colors hover:text-foreground cursor-pointer"
              >
                <ArrowLeft className="h-3.5 w-3.5" />
                Другой email
              </button>
              <button
                type="button"
                disabled={busy}
                onClick={async () => {
                  if (await sendCode()) setNotice((n) => n ?? 'Отправили новый код')
                }}
                className="text-muted transition-colors hover:text-foreground disabled:opacity-40 cursor-pointer"
              >
                Отправить ещё раз
              </button>
            </div>
          </form>
        )}

        {notice && <p className="mt-4 text-center text-xs text-secondary">{notice}</p>}
        {error && <p className="mt-4 text-center text-xs text-domain-danger">{error}</p>}
      </Card>
    </div>
  )
}
