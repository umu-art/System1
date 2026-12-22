import { logout } from '@/lib/auth'
import { useLocale } from '@/studio/locale'
import { notify } from '@/studio/Notifications'

export function useSignOut() {
  const { t } = useLocale()
  return async (onSignedOut?: () => void) => {
    try {
      await logout(onSignedOut)
    } catch {
      notify.error(t('Не удалось выйти. Попробуйте ещё раз.', 'Could not sign out. Try again.'))
    }
  }
}
