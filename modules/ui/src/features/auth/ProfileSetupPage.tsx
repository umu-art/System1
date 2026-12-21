import { useQueryClient } from '@tanstack/react-query'
import { ResponseError, type OwnerDto } from 's1-ui-api'
import { useState, type FormEvent } from 'react'
import { authApi } from '@/lib/api'
import { logout } from '@/lib/auth'
import { queryKeys } from '@/lib/query-keys'
import { useLocale } from '@/studio/locale'
import { AuthLayout, SubmitButton } from './AuthLayout'
import s from './Auth.module.css'

export function ProfileSetupPage({ me }: { me: OwnerDto }) {
  const { t } = useLocale()
  const queryClient = useQueryClient()
  const logoutError = t('Не удалось выйти. Попробуйте ещё раз.', 'Could not sign out. Try again.')
  const [firstName, setFirstName] = useState(me.firstName ?? '')
  const [lastName, setLastName] = useState(me.lastName ?? '')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState(false)

  async function onSubmit(e: FormEvent) {
    e.preventDefault()
    if (busy || !firstName.trim() || !lastName.trim()) return
    setBusy(true)
    setError(false)
    try {
      const owner = await authApi.updateMe({
        updateMeRequest: { firstName: firstName.trim(), lastName: lastName.trim() },
      })
      queryClient.setQueryData(queryKeys.me(), owner)
    } catch (err) {
      if (err instanceof ResponseError && err.response.status === 401) {
        await logout(logoutError)
        setBusy(false)
        return
      }
      setError(true)
      setBusy(false)
    }
  }

  return (
    <AuthLayout
      title={t('Как вас зовут?', 'What’s your name?')}
      subtitle={<bdi>{me.email}</bdi>}
      assembled
    >
      <form onSubmit={onSubmit} className={s.form} aria-busy={busy}>
        <label>
          {t('Имя', 'First name')}
          <input
            id="setup-first-name"
            name="given-name"
            required
            autoComplete="given-name"
            maxLength={255}
            readOnly={busy}
            value={firstName}
            onChange={(e) => setFirstName(e.target.value)}
          />
        </label>
        <label>
          {t('Фамилия', 'Last name')}
          <input
            id="setup-last-name"
            name="family-name"
            required
            autoComplete="family-name"
            maxLength={255}
            readOnly={busy}
            value={lastName}
            onChange={(e) => setLastName(e.target.value)}
          />
        </label>
        {error && (
          <p role="alert" className={s.error}>
            {t(
              'Не удалось сохранить имя. Попробуйте ещё раз.',
              'Couldn’t save your name. Please try again.',
            )}
          </p>
        )}
        <SubmitButton busy={busy} disabled={!firstName.trim() || !lastName.trim()}>
          {t('Продолжить', 'Continue')}
        </SubmitButton>
        <div className={s.actions}>
          <button
            type="button"
            disabled={busy}
            onClick={() => {
              setBusy(true)
              void logout(logoutError).then(() => setBusy(false))
            }}
          >
            {t('Выйти', 'Sign out')}
          </button>
        </div>
      </form>
    </AuthLayout>
  )
}
