import { Globe2, Loader2 } from 'lucide-react'
import type { ReactNode } from 'react'
import { System1LogoMotion } from '@/components/s1/System1LogoMotion'
import { Icon } from '@/studio/Icon'
import { useLocale } from '@/studio/locale'
import s from './Auth.module.css'

function LanguagePicker() {
  const { locale, setLocale, t } = useLocale()
  return (
    <label className={s.language}>
      <Globe2 aria-hidden size={16} strokeWidth={1.65} />
      <span aria-hidden>{t('Русский', 'English')}</span>
      <Icon name="down" size={14} />
      <select
        aria-label={t('Язык', 'Language')}
        value={locale}
        onChange={(e) => setLocale(e.target.value === 'ru' ? 'ru' : 'en')}
      >
        <option value="ru" lang="ru">
          Русский
        </option>
        <option value="en" lang="en">
          English
        </option>
      </select>
    </label>
  )
}

interface Props {
  title: string
  subtitle?: ReactNode
  children: ReactNode
  assembled?: boolean
  footer?: ReactNode
}

export function AuthLayout({ title, subtitle, children, assembled, footer }: Props) {
  return (
    <main className={s.page} data-auth="">
      <div className={s.art}>
        <img src="/login-hero.jpg" alt="" fetchPriority="high" draggable={false} />
      </div>
      <div className={s.panel}>
        <div className={s.top}>
          <LanguagePicker />
        </div>
        <div className={s.content}>
          <div className={s.mark} aria-hidden>
            <System1LogoMotion assembled={assembled} height={134} />
          </div>
          <h1>{title}</h1>
          {subtitle && <p className={s.subtitle}>{subtitle}</p>}
          {children}
        </div>
        <div className={s.footer}>{footer}</div>
      </div>
    </main>
  )
}

export function SubmitButton({
  busy,
  disabled,
  children,
}: {
  busy: boolean
  disabled?: boolean
  children: ReactNode
}) {
  return (
    <button className={s.primary} type="submit" disabled={busy || disabled}>
      {busy && <Loader2 aria-hidden size={17} className={s.progress} />}
      {children}
    </button>
  )
}
