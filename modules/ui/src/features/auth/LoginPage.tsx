import { useQueryClient } from '@tanstack/react-query'
import { useEffect, useRef, useState, type FormEvent } from 'react'
import { ResponseError } from 's1-ui-api'
import { authApi } from '@/lib/api'
import { queryKeys } from '@/lib/query-keys'
import { Icon } from '@/studio/Icon'
import { useLocale } from '@/studio/locale'
import { AuthLayout, SubmitButton } from './AuthLayout'
import { Providers } from './Providers'
import s from './Auth.module.css'

function oauthError() {
  const reason = new URLSearchParams(window.location.search).get('error')
  switch (reason) {
    case null:
      return null
    case 'denied':
      return 'cancelled'
    case 'no_email':
      return 'noEmail'
    case 'not_allowed':
      return 'providerDenied'
    default:
      return 'providerFailed'
  }
}

export function LoginPage() {
  const { t } = useLocale()
  const queryClient = useQueryClient()
  const messages = {
    cancelled: t('Вход отменён.', 'Sign-in cancelled.'),
    providerDenied: t(
      'Вход с этим аккаунтом недоступен. Выберите другой аккаунт.',
      'You can’t sign in with this account. Choose another one.',
    ),
    providerFailed: t(
      'Не удалось войти. Попробуйте ещё раз или войдите по почте.',
      'Try again or sign in with your email.',
    ),
    noEmail: t(
      'Сервис не передал ваш адрес. Войдите по коду из письма.',
      'The provider did not share your email. Sign in with an email code.',
    ),
    restricted: t(
      'Вход с этой почтой недоступен. Укажите другой адрес.',
      'You can’t sign in with this email. Try another address.',
    ),
    failed: t('Не удалось войти. Попробуйте ещё раз.', 'Couldn’t sign in. Please try again.'),
    email: t('Введите адрес в формате name@example.com', 'Enter an address like name@example.com'),
    send: t(
      'Не удалось отправить код. Попробуйте ещё раз.',
      'Couldn’t send a code. Please try again.',
    ),
    invalid: t(
      'Неверный код или срок его действия истёк. Проверьте код или запросите новый.',
      'This code is incorrect or expired. Check the code or request a new one.',
    ),
    recent: t(
      'Код уже запрашивали. Проверьте почту или попробуйте ещё раз чуть позже.',
      'A code was recently requested. Check your inbox or try again later.',
    ),
    resent: t('Новый код отправлен.', 'A new code has been sent.'),
  }
  const [step, setStep] = useState<'email' | 'code'>('email')
  const [email, setEmail] = useState('')
  const [code, setCode] = useState('')
  const [pending, setPending] = useState<'send' | 'verify' | 'resend' | null>(null)
  const [feedback, setFeedback] = useState<keyof typeof messages | null>(oauthError)
  const emailField = useRef<HTMLInputElement>(null)
  const codeField = useRef<HTMLInputElement>(null)
  const busy = pending !== null
  const isCode = step === 'code'
  const isError =
    feedback !== null && feedback !== 'resent' && feedback !== 'recent' && feedback !== 'cancelled'
  const fieldError = feedback === 'invalid' || feedback === 'email' || feedback === 'restricted'
  const providerFeedback =
    feedback === 'cancelled' ||
    feedback === 'providerDenied' ||
    feedback === 'providerFailed' ||
    feedback === 'noEmail'

  useEffect(() => {
    const url = new URL(window.location.href)
    if (url.searchParams.has('error')) {
      url.searchParams.delete('error')
      window.history.replaceState(window.history.state, '', url)
    }
  }, [])

  useEffect(() => {
    if (!busy && isCode) {
      codeField.current?.focus()
      if (feedback === 'invalid') codeField.current?.select()
    }
  }, [busy, isCode, feedback])

  async function sendCode() {
    if (busy) return
    if (!isCode && !emailField.current?.validity.valid) {
      setFeedback('email')
      emailField.current?.focus()
      return
    }
    setPending(isCode ? 'resend' : 'send')
    setFeedback(null)
    try {
      await authApi.sendCode({ sendCodeRequest: { email: email.trim() } })
      setCode('')
      setStep('code')
      if (isCode) setFeedback('resent')
    } catch (error) {
      const status = error instanceof ResponseError ? error.response.status : undefined
      if (status === 429) {
        setStep('code')
        setFeedback('recent')
      } else if (status === 403 || status === 400) {
        setStep('email')
        setCode('')
        setFeedback(status === 403 ? 'restricted' : 'email')
      } else {
        setFeedback('send')
      }
    } finally {
      setPending(null)
    }
  }

  async function submit(e: FormEvent) {
    e.preventDefault()
    if (busy) return
    if (!isCode) return sendCode()
    if (code.length !== 6) return
    setPending('verify')
    setFeedback(null)
    try {
      const owner = await authApi.login({ loginRequest: { email: email.trim(), code } })
      queryClient.setQueryData(queryKeys.me(), owner)
    } catch (error) {
      const status = error instanceof ResponseError ? error.response.status : undefined
      if (status === 403) {
        setStep('email')
        setCode('')
        setFeedback('restricted')
      } else {
        setFeedback(status === 401 || status === 400 ? 'invalid' : 'failed')
      }
      setPending(null)
    }
  }

  const feedbackNode = feedback && (
    <p
      id="login-feedback"
      role={isError ? 'alert' : 'status'}
      className={isError ? s.error : s.notice}
    >
      {messages[feedback]}
    </p>
  )
  return (
    <AuthLayout
      assembled={isCode || pending === 'send'}
      title={
        isCode
          ? t('Проверьте почту', 'Check your email')
          : t('Войти в System1', 'Sign in to System1')
      }
      subtitle={
        isCode && (
          <>
            {t('Введите 6 цифр из письма', 'Enter the six-digit code sent to')}{' '}
            <bdi>{email.trim()}</bdi>
          </>
        )
      }
      footer={t(
        'Продолжая, вы соглашаетесь с политикой конфиденциальности и правилами обработки персональных данных.',
        'By continuing, you agree to our privacy policy and personal data processing rules.',
      )}
    >
      <form key={step} onSubmit={submit} className={s.form} noValidate aria-busy={busy}>
        {isCode ? (
          <>
            <input
              ref={codeField}
              id="login-code"
              className={s.code}
              inputMode="numeric"
              autoComplete="one-time-code"
              aria-label={t('Код из письма, 6 цифр', '6-digit email code')}
              aria-invalid={fieldError}
              aria-describedby={feedback && !providerFeedback ? 'login-feedback' : undefined}
              required
              readOnly={busy}
              value={code}
              onChange={(e) => {
                setCode(e.target.value.replace(/\D/g, '').slice(0, 6))
                setFeedback(null)
              }}
              placeholder="000000"
            />
            {feedbackNode}
            <SubmitButton busy={pending === 'verify'} disabled={busy || code.length !== 6}>
              {t('Войти', 'Sign in')}
            </SubmitButton>
            <div className={s.actions}>
              <button
                type="button"
                disabled={busy}
                onClick={() => {
                  setStep('email')
                  setCode('')
                  setFeedback(null)
                  requestAnimationFrame(() => emailField.current?.focus())
                }}
              >
                <Icon name="back" size={15} />
                {t('Другой адрес', 'Change email')}
              </button>
              <button type="button" disabled={busy} onClick={sendCode}>
                {pending === 'resend'
                  ? t('Отправляем…', 'Sending…')
                  : t('Отправить ещё раз', 'Resend code')}
              </button>
            </div>
          </>
        ) : (
          <>
            <input
              ref={emailField}
              type="email"
              id="login-email"
              name="email"
              required
              readOnly={busy}
              autoComplete="email"
              autoCapitalize="none"
              spellCheck={false}
              maxLength={255}
              aria-label={t('Электронная почта', 'Email address')}
              aria-invalid={fieldError}
              aria-describedby={feedback && !providerFeedback ? 'login-feedback' : undefined}
              placeholder={t('Электронная почта', 'Email address')}
              value={email}
              onChange={(e) => {
                setEmail(e.target.value)
                setFeedback(null)
              }}
            />
            {!providerFeedback && feedbackNode}
            <SubmitButton busy={busy}>{t('Получить код', 'Send me a code')}</SubmitButton>
            <Providers busy={busy} />
            {providerFeedback && feedbackNode}
          </>
        )}
      </form>
    </AuthLayout>
  )
}
