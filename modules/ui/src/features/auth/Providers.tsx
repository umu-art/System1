import { useLocale } from '@/studio/locale'
import yandexRu from './brands/yandex-ru.svg'
import yandexEn from './brands/yandex-en.svg'
import vk from './brands/vk.svg'
import s from './Auth.module.css'

export function Providers({ busy }: { busy: boolean }) {
  const { t } = useLocale()
  return (
    <div inert={busy} role="group" aria-labelledby="providers-label">
      <p className={s.divider} id="providers-label">
        {t('Или войдите с помощью', 'Or sign in with')}
      </p>
      <div className={s.providers}>
        <a
          href="/api/owners/oauth/yandex"
          aria-label={t('Войти с Яндекс ID', 'Sign in with Yandex ID')}
        >
          <img className={s.yandex} src={t(yandexRu, yandexEn)} alt="" />
        </a>
        <a href="/api/owners/oauth/vk" aria-label={t('Войти с VK ID', 'Sign in with VK ID')}>
          <img src={vk} width="28" height="28" alt="" />
          VK ID
        </a>
      </div>
    </div>
  )
}
