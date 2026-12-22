import { useLocale } from '../locale'
import type { SettingsTab } from '../routes'
import { Skeleton } from '../Skeleton'
import s from './Settings.module.css'

export function SettingsRowsLoading({ section }: { section: SettingsTab }) {
  const { t } = useLocale()
  const label = {
    channels: t('Загрузка каналов…', 'Loading channels…'),
    keys: t('Загрузка ключей…', 'Loading keys…'),
    payments: t('Загрузка подключения…', 'Loading connection…'),
  }[section]
  return (
    <div className={s.list} role="status" aria-label={label}>
      {Array.from({ length: section === 'payments' ? 1 : 2 }, (_, i) => (
        <div key={i}>
          <div className={s.row}>
            <span className={s.channelIcon}>
              <Skeleton height="100%" radius={section === 'channels' ? '50%' : 11} />
            </span>
            <div className={s.details}>
              <Skeleton width={i ? 58 : 84} style={{ marginBlock: '3px 9px' }} />
              <Skeleton width={i ? 146 : 124} height={11} style={{ marginBottom: 4 }} />
            </div>
            {section !== 'keys' && (
              <span className={s.connected}>
                <Skeleton width={84} height={12} style={{ marginBlock: 3 }} />
              </span>
            )}
            <Skeleton className={s.loadingAction} width={94} height={34} radius={9} />
          </div>
        </div>
      ))}
    </div>
  )
}

export function SettingsLoading({ section = 'channels' }: { section?: SettingsTab }) {
  const { t } = useLocale()
  return (
    <section className={s.page}>
      <header className={s.header}>
        <span className={s.menu}>
          <Skeleton width={20} height={20} />
        </span>
        <h1>{t('Настройки', 'Settings')}</h1>
        <span className={s.compact}>
          <Skeleton width={110} height={34} radius={9} />
        </span>
      </header>
      <div className={s.scroll}>
        <div className={s.layout}>
          <div className={s.nav} aria-hidden="true">
            <div>
              <strong>
                <Skeleton width={94} height={13} />
              </strong>
              {[66, 54, 72].map((width) => (
                <div className={s.loadingTab} key={width}>
                  <Skeleton width={17} height={17} />
                  <Skeleton width={width} />
                </div>
              ))}
            </div>
          </div>
          <div className={s.content}>
            <div className={s.heading}>
              <Skeleton width={88} height={20} />
              {section !== 'payments' && <Skeleton width={144} height={36} radius={9} />}
            </div>
            <SettingsRowsLoading section={section} />
          </div>
        </div>
      </div>
    </section>
  )
}
