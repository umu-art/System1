import { toast, Toaster } from 'sonner'
import { Icon } from './Icon'
import { useLocale } from './locale'
import s from './Notifications.module.css'

const toasterId = 'studio'
// Older browsers cannot position a notice above a growing message composer.
const canAnchor = typeof CSS !== 'undefined' && CSS.supports('bottom', 'anchor(top)')

export const notify = {
  success(message: string) {
    const id = toast.success(message, { toasterId })
    return () => {
      toast.dismiss(id)
    }
  },
  error(message: string) {
    toast.error(message, { toasterId, id: 'studio-error', duration: 5000 })
  },
}

export function Notifications() {
  const { t } = useLocale()
  return (
    <Toaster
      id={toasterId}
      className={s.stack}
      customAriaLabel={t('Уведомления', 'Notifications')}
      position={canAnchor ? 'bottom-center' : 'top-center'}
      duration={3200}
      offset={76}
      mobileOffset={76}
      gap={8}
      expand
      icons={{
        success: <Icon name="done" size={18} />,
        error: <Icon name="info" size={18} />,
      }}
      toastOptions={{ unstyled: true, classNames: { toast: s.notice, icon: s.icon } }}
    />
  )
}
