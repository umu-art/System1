import {
  useId,
  useRef,
  useState,
  type ComponentProps,
  type ReactNode,
  type SyntheticEvent,
} from 'react'
import { ResponseError } from 's1-ui-api'
import { useLocale } from '@/studio/locale'
import { Icon } from '../Icon'
import s from './Settings.module.css'

export interface PanelProps {
  serviceId: string
  busy: boolean
  setBusy: (busy: boolean) => void
}

export function statusCode(error: unknown) {
  return error instanceof ResponseError ? error.response.status : undefined
}

export function useWrite(setBusy: PanelProps['setBusy']) {
  const { t } = useLocale()
  const locked = useRef(false)
  const [error, setError] = useState('')
  const [notice, setNotice] = useState('')

  function clear() {
    setError('')
    setNotice('')
  }

  // Keep credentials in the form only. Mutation cache entries outlive the form.
  async function submit(
    request: () => Promise<void>,
    success: string,
    failure: (status: number | undefined, cause: unknown) => string,
  ) {
    if (locked.current) return
    locked.current = true
    setBusy(true)
    clear()
    try {
      await request()
      setNotice(success)
    } catch (cause) {
      const status = statusCode(cause)
      if (status === 401) setError(t('Войдите в аккаунт ещё раз.', 'Sign in again to continue.'))
      else if (status === 403)
        setError(
          t('Нет доступа к настройкам этого сервиса.', 'You do not have access to these settings.'),
        )
      else setError(failure(status, cause))
    } finally {
      locked.current = false
      setBusy(false)
    }
  }

  return { error, setError, notice, clear, submit }
}

export function Feedback({ message }: { message: string }) {
  return (
    <div className={s.feedback} role="status">
      {message && (
        <>
          <Icon name="check" size={15} />
          {message}
        </>
      )}
    </div>
  )
}

export function LoadError({ children, onRetry }: { children: ReactNode; onRetry: () => void }) {
  const { t } = useLocale()
  return (
    <div className={s.failure} role="alert">
      <span>{children}</span>
      <button type="button" className={s.secondary} onClick={onRetry}>
        {t('Повторить', 'Retry')}
      </button>
    </div>
  )
}

// Browser password managers treat type="password" as a sign-in field even with
// autocomplete disabled. Keep the native mask where text-security is unavailable.
const canMaskText = typeof CSS !== 'undefined' && CSS.supports?.('-webkit-text-security', 'disc')
const secretStyle = { WebkitTextSecurity: 'disc', letterSpacing: '0.03em' }

function preventTransfer(event: SyntheticEvent) {
  event.preventDefault()
}

export function SettingsInput({ name, type, ...props }: ComponentProps<'input'>) {
  const secret = name === 'secret'
  const blockTransfer = secret ? preventTransfer : undefined
  return (
    <input
      {...props}
      name={name}
      type={secret ? (canMaskText ? 'text' : 'password') : type}
      style={secret ? secretStyle : props.style}
      autoComplete="off"
      autoCapitalize="none"
      autoCorrect="off"
      spellCheck={false}
      data-1p-ignore="true"
      data-lpignore="true"
      data-bwignore="true"
      onCopy={blockTransfer}
      onCut={blockTransfer}
      onDragStart={blockTransfer}
    />
  )
}

export function SecretField({
  label,
  hint,
  placeholder,
  focus = false,
}: {
  label: string
  hint: string
  placeholder: string
  focus?: boolean
}) {
  const hintId = useId()
  return (
    <>
      <label className={s.field}>
        {label}
        <SettingsInput
          aria-describedby={hintId}
          name="secret"
          placeholder={placeholder}
          autoFocus={focus}
          required
        />
      </label>
      <p className={s.note} id={hintId}>
        {hint}
      </p>
    </>
  )
}

export function Actions({
  busy,
  onCancel,
  children,
  extra,
  danger = false,
}: {
  busy: boolean
  onCancel: () => void
  children: ReactNode
  extra?: ReactNode
  danger?: boolean
}) {
  const { t } = useLocale()
  return (
    <div className={s.actions}>
      {extra}
      <button type="button" className={s.cancel} autoFocus={danger} onClick={onCancel}>
        {t('Отмена', 'Cancel')}
      </button>
      <button
        type="submit"
        className={danger ? s.danger : s.primary}
        disabled={busy}
        aria-busy={busy}
      >
        {busy && <span aria-hidden="true" className={s.spinner} />}
        {children}
      </button>
    </div>
  )
}
