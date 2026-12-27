import { useState } from 'react'
import { useLocale } from '@/studio/locale'
import { navigate } from '@/lib/router'
import { studioPath, type SettingsTab } from '../routes'
import { StudioLink } from '../StudioLink'
import { Icon } from '../Icon'
import { Select } from '../Select'
import { Channels } from './Channels'
import { Payments } from './Payments'
import { ApiKeys } from './ApiKeys'
import s from './Settings.module.css'

interface SettingsProps {
  serviceId: string
  serviceName: string
  section: SettingsTab
  onMenu: () => void
}

export function Settings(props: SettingsProps) {
  return <ServiceSettings key={props.serviceId} {...props} />
}

function ServiceSettings({ serviceId, serviceName, onMenu, section }: SettingsProps) {
  const { t } = useLocale()
  const [busy, setBusy] = useState(false)
  const tabs = [
    { id: 'channels', label: t('Каналы', 'Channels'), icon: 'chat', panel: Channels },
    { id: 'payments', label: t('Оплата', 'Payments'), icon: 'card', panel: Payments },
    { id: 'keys', label: t('Ключи API', 'API keys'), icon: 'stKey', panel: ApiKeys },
  ] as const
  const { panel: Panel, label: title } = tabs.find((tab) => tab.id === section)!

  return (
    <section className={s.page}>
      <header className={s.header}>
        <button
          className={s.menu}
          type="button"
          onClick={onMenu}
          aria-label={t('Открыть меню', 'Open menu')}
        >
          <Icon name="menu" />
        </button>
        <h1>{t('Настройки', 'Settings')}</h1>
        {serviceId && (
          <span className={s.compact}>
            <Select
              name="page"
              aria-label={t('Раздел настроек', 'Settings section')}
              disabled={busy}
              value={section}
              renderValue={(_, label) => label}
              renderOption={(value, label) => {
                const tab = tabs.find((tab) => tab.id === value)
                return (
                  <span className={s.tabOption}>
                    {tab && <Icon name={tab.icon} size={17} />}
                    {label}
                  </span>
                )
              }}
              onValueChange={(value) => {
                const choice = tabs.find((tab) => tab.id === value)
                if (choice) navigate(studioPath(serviceId, { section: 'settings', tab: choice.id }))
              }}
            >
              <optgroup label={serviceName}>
                {tabs.map(({ id, label }) => (
                  <option key={id} value={id}>
                    {label}
                  </option>
                ))}
              </optgroup>
            </Select>
          </span>
        )}
      </header>
      {serviceId ? (
        <div className={s.scroll}>
          <div className={s.layout}>
            <nav className={s.nav} aria-label={t('Разделы настроек', 'Settings sections')}>
              <div>
                <strong>{serviceName}</strong>
                {tabs.map(({ id, label, icon }) => (
                  <StudioLink
                    key={id}
                    route={{ section: 'settings', tab: id }}
                    serviceId={serviceId}
                    aria-disabled={busy && id !== section}
                    aria-current={section === id ? 'page' : undefined}
                    onFollow={() => {
                      if (!busy) navigate(studioPath(serviceId, { section: 'settings', tab: id }))
                    }}
                  >
                    <Icon name={icon} size={17} />
                    {label}
                  </StudioLink>
                ))}
              </div>
            </nav>
            <section className={s.content} aria-label={title}>
              <Panel serviceId={serviceId} busy={busy} setBusy={setBusy} />
            </section>
          </div>
        </div>
      ) : (
        <p className={s.empty}>
          {t(
            'Выберите сервис, чтобы настроить подключения.',
            'Choose a service to manage connections.',
          )}
        </p>
      )}
    </section>
  )
}
