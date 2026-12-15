import { useQueryClient } from '@tanstack/react-query'
import { AlertCircle, ArrowLeft, Info, Loader2 } from 'lucide-react'
import { AnimatePresence, motion } from 'motion/react'
import { useCallback, useRef, useState, type FormEvent } from 'react'
import { ResponseError } from 's1-ui-api'
import { System1LogoMotion } from '@/components/s1/System1LogoMotion'
import { Button, Input } from '@/components/ui'
import { authApi } from '@/lib/api'
import { queryKeys } from '@/lib/query-keys'
import { navigate } from '@/lib/router'
import { cn } from '@/lib/utils'

// Причины, с которыми сервис возвращает на /login после неудачного входа через OAuth.
const OAUTH_ERRORS: Record<string, string> = {
  denied: 'Вход отменён',
  no_email: 'Сервис входа не передал email. Войдите по коду из письма',
  not_allowed: 'Регистрация ограничена',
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
  const [assembling, setAssembling] = useState(false)
  const [error, setError] = useState<string | null>(takeOAuthError)
  const [notice, setNotice] = useState<string | null>(null)
  const pendingActionRef = useRef<(() => void | Promise<void>) | null>(null)

  const locked = busy || assembling

  const runAfterAssembly = useCallback(
    (action: () => void | Promise<void>) => {
      if (locked) return
      setError(null)
      setNotice(null)
      pendingActionRef.current = action
      setAssembling(true)
    },
    [locked],
  )

  const handleLogoAssembled = useCallback(() => {
    const action = pendingActionRef.current
    if (!action) return
    pendingActionRef.current = null
    void action()
  }, [])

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
      if (status === 403) {
        setError('Регистрация ограничена')
        return false
      }
      setError(status === 400 ? 'Проверьте email' : 'Не удалось отправить код, попробуйте ещё раз')
      return false
    } finally {
      setBusy(false)
    }
  }

  const onEmailSubmit = (e: FormEvent) => {
    e.preventDefault()
    if (!email.trim()) return
    runAfterAssembly(async () => {
      const ok = await sendCode()
      setAssembling(false)
      if (ok) {
        setCode('')
        setStep('code')
      }
    })
  }

  const onOAuthClick = (href: string) => {
    runAfterAssembly(() => {
      window.location.assign(href)
    })
  }

  const onCodeSubmit = (e: FormEvent) => {
    e.preventDefault()
    if (code.length !== 6) return
    runAfterAssembly(async () => {
      setBusy(true)
      setError(null)
      setNotice(null)
      try {
        const owner = await authApi.login({ loginRequest: { email: email.trim(), code } })
        queryClient.setQueryData(queryKeys.me(), owner)
        navigate('/dashboard', { replace: true })
      } catch (err) {
        const status = statusOf(err)
        setError(
          status === 401
            ? 'Код неверный или истёк'
            : status === 403
              ? 'Регистрация ограничена'
              : 'Не удалось войти, попробуйте ещё раз',
        )
        setBusy(false)
        setAssembling(false)
      }
    })
  }

  return (
    <div className="grid min-h-screen w-full grid-cols-1 bg-background text-foreground lg:grid-cols-2">
      {/* Left column: Logo motion + 2 phrases + Auth frame */}
      <div className="flex min-h-screen flex-col items-center justify-center px-6 py-10 sm:px-12">
        <div className="flex w-full max-w-[480px] flex-col items-center">
          {/* Animated logo slot (auto-assembles on auth action) */}
          <div className="-mt-3 mb-2 flex items-center justify-center">
            <System1LogoMotion
              assembled={assembling}
              onAssembled={handleLogoAssembled}
              height={200}
              className="w-[232px]"
            />
          </div>

          {/* Two editorial phrases */}
          <div className="mb-7 text-center">
            <h1 className="text-balance text-[30px] font-medium leading-[1.12] tracking-[-0.03em] text-foreground sm:whitespace-nowrap sm:text-[38px]">
              {step === 'email' ? 'Запустите свою идею' : 'Проверьте почту'}
            </h1>
            <p className="mt-2.5 text-balance text-[15px] leading-relaxed text-secondary sm:whitespace-nowrap">
              {step === 'email' ? (
                'Среда, в которой процессы работают сами'
              ) : (
                <>
                  Отправили 6-значный код на{' '}
                  <span className="font-medium text-foreground">{email.trim()}</span>
                </>
              )}
            </p>
          </div>

          {/* Auth frame */}
          <div
            aria-busy={locked}
            className={cn(
              'w-full max-w-[400px] rounded-[24px] border border-border-strong/75 bg-surface p-7 shadow-[0_12px_40px_rgba(0,0,0,0.06)] dark:shadow-[0_18px_48px_rgba(0,0,0,0.45)] transition-opacity duration-200',
              locked && 'pointer-events-none opacity-65 select-none',
            )}
          >
            <AnimatePresence mode="wait" initial={false}>
              {step === 'email' ? (
                <motion.form
                  key="step-email"
                  initial={{ opacity: 0, y: 4 }}
                  animate={{ opacity: 1, y: 0 }}
                  exit={{ opacity: 0, y: -4 }}
                  transition={{ duration: 0.16 }}
                  onSubmit={onEmailSubmit}
                  className="space-y-3"
                >
                  <button
                    type="button"
                    disabled={locked}
                    onClick={() => onOAuthClick('/api/owners/oauth/yandex')}
                    className="flex h-11 w-full items-center justify-center gap-2.5 rounded-xl border border-border bg-elevated/85 text-sm font-medium text-foreground transition-colors hover:border-border-strong hover:bg-elevated cursor-pointer disabled:cursor-not-allowed"
                  >
                    <span className="flex h-5 w-5 items-center justify-center rounded-full bg-[#fc3f1d] text-[11px] font-bold text-white">
                      Я
                    </span>
                    Войти с Яндекс ID
                  </button>

                  <button
                    type="button"
                    disabled={locked}
                    onClick={() => onOAuthClick('/api/owners/oauth/vk')}
                    className="flex h-11 w-full items-center justify-center gap-2.5 rounded-xl border border-border bg-elevated/85 text-sm font-medium text-foreground transition-colors hover:border-border-strong hover:bg-elevated cursor-pointer disabled:cursor-not-allowed"
                  >
                    <span className="flex h-5 w-5 items-center justify-center rounded-md bg-[#0077ff] text-[9px] font-bold text-white">
                      VK
                    </span>
                    Войти с VK ID
                  </button>

                  <div className="py-1 text-center font-mono text-[10px] uppercase tracking-[0.18em] text-muted">
                    или
                  </div>

                  <Input
                    id="login-email"
                    type="email"
                    required
                    autoFocus
                    disabled={locked}
                    autoComplete="email"
                    maxLength={255}
                    aria-label="Email"
                    value={email}
                    onChange={(e) => setEmail(e.target.value)}
                    placeholder="Введите ваш email"
                    className="h-11 rounded-xl px-3.5"
                  />

                  <Button
                    type="submit"
                    variant="primary"
                    className="h-11 w-full rounded-xl text-sm font-medium"
                    disabled={locked || !email.trim()}
                  >
                    {locked && <Loader2 className="h-4 w-4 animate-spin" />}
                    <span>Получить код</span>
                  </Button>

                  <p className="pt-1 text-center text-[11px] leading-[1.45] text-muted text-balance">
                    Продолжая, вы соглашаетесь с&nbsp;политикой конфиденциальности
                    и&nbsp;правилами обработки персональных данных
                  </p>
                </motion.form>
              ) : (
                <motion.form
                  key="step-code"
                  initial={{ opacity: 0, y: 4 }}
                  animate={{ opacity: 1, y: 0 }}
                  exit={{ opacity: 0, y: -4 }}
                  transition={{ duration: 0.16 }}
                  onSubmit={onCodeSubmit}
                  className="space-y-3.5"
                >
                  <Input
                    id="login-code"
                    autoFocus
                    disabled={locked}
                    inputMode="numeric"
                    autoComplete="one-time-code"
                    aria-label="Код из письма"
                    value={code}
                    onChange={(e) => setCode(e.target.value.replace(/\D/g, '').slice(0, 6))}
                    placeholder="000000"
                    className="h-12 rounded-xl text-center font-mono text-lg tracking-[0.42em]"
                  />

                  <Button
                    type="submit"
                    variant="primary"
                    className="h-11 w-full rounded-xl text-sm font-medium"
                    disabled={locked || code.length !== 6}
                  >
                    {locked && <Loader2 className="h-4 w-4 animate-spin" />}
                    <span>Войти</span>
                  </Button>

                  <div className="flex items-center justify-between pt-1 text-xs">
                    <button
                      type="button"
                      disabled={locked}
                      onClick={() => {
                        setStep('email')
                        setError(null)
                        setNotice(null)
                      }}
                      className="inline-flex items-center gap-1 text-muted transition-colors hover:text-foreground cursor-pointer disabled:opacity-40"
                    >
                      <ArrowLeft className="h-3.5 w-3.5" />
                      Другой email
                    </button>
                    <button
                      type="button"
                      disabled={locked}
                      onClick={async () => {
                        if (await sendCode()) setNotice((n) => n ?? 'Отправили новый код')
                      }}
                      className="text-muted transition-colors hover:text-foreground disabled:opacity-40 cursor-pointer"
                    >
                      Отправить ещё раз
                    </button>
                  </div>
                </motion.form>
              )}
            </AnimatePresence>

            {notice && (
              <div className="mt-4 flex items-start gap-2 rounded-xl border border-border-strong bg-elevated/70 px-3 py-2 text-xs text-secondary">
                <Info className="mt-0.5 h-3.5 w-3.5 shrink-0 text-foreground" />
                <span>{notice}</span>
              </div>
            )}

            {error && (
              <div className="mt-4 flex items-start gap-2 rounded-xl border border-domain-danger/30 bg-domain-danger/10 px-3 py-2 text-xs text-domain-danger">
                <AlertCircle className="mt-0.5 h-3.5 w-3.5 shrink-0" />
                <span>{error}</span>
              </div>
            )}
          </div>
        </div>
      </div>

      {/* Right column: Editorial team illustration with ambient bleed */}
      <aside className="relative hidden lg:flex lg:items-center lg:justify-center lg:py-12 lg:pl-4 lg:pr-12 xl:pr-20">
        {/* Subtle ambient bleed behind the artwork so it merges with the dark canvas */}
        <img
          src="/login-hero.jpg"
          alt=""
          aria-hidden="true"
          className="pointer-events-none absolute h-[min(760px,calc(100vh-110px))] w-full max-w-[520px] scale-105 rounded-[36px] object-cover opacity-0 blur-[72px] saturate-125 dark:opacity-[0.14]"
        />

        <div className="relative h-[min(780px,calc(100vh-96px))] w-full max-w-[540px] overflow-hidden rounded-[24px] select-none">
          <img
            src="/login-hero.jpg"
            alt="Команда System1 запускает бумажные самолётики"
            draggable={false}
            className="h-full w-full object-cover object-center dark:brightness-[0.92] dark:contrast-[1.03]"
          />
          <div className="pointer-events-none absolute inset-0 bg-[radial-gradient(ellipse_at_center,transparent_62%,rgba(7,7,9,0.42)_100%)] opacity-0 dark:opacity-100" />
          <div className="pointer-events-none absolute inset-0 rounded-[24px] ring-1 ring-inset ring-white/[0.07] opacity-0 dark:opacity-100" />
        </div>
      </aside>
    </div>
  )
}
