import type { ReactNode, RefObject } from 'react'
import { Icon } from '../Icon'
import { useLocale } from '../locale'
import { Skeleton } from '../Skeleton'
import styles from './Audience.module.css'

type MenuProps = { onMenu?: () => void }

export function AudienceHeader({ onMenu, children }: MenuProps & { children?: ReactNode }) {
  const { t } = useLocale()
  return (
    <header className={styles.header}>
      <button
        type="button"
        className={styles.menu}
        disabled={!onMenu}
        onClick={onMenu}
        aria-label={t('Открыть меню', 'Open menu')}
      >
        <Icon name="menu" />
      </button>
      <h1>{t('Аудитория', 'Audience')}</h1>
      <span aria-live="polite">{children}</span>
    </header>
  )
}

export function AudienceSearch({
  search = '',
  onSearch,
  searchField,
}: {
  searchField?: RefObject<HTMLInputElement | null>
  search?: string
  onSearch?: (value: string) => void
}) {
  const { t } = useLocale()
  const placeholder = t('Поиск по имени, телефону или почте', 'Search by name, phone or email')
  return (
    <div className={styles.search}>
      <label>
        <Icon name="search" size={16} />
        <input
          ref={searchField}
          type="search"
          autoComplete="off"
          value={search}
          disabled={!onSearch}
          placeholder={placeholder}
          aria-label={placeholder}
          onChange={(event) => onSearch?.(event.target.value)}
        />
      </label>
      {search && (
        <button
          type="button"
          className={styles.clear}
          aria-label={t('Очистить поиск', 'Clear search')}
          onClick={() => {
            onSearch?.('')
            searchField?.current?.focus()
          }}
        >
          <Icon name="x" size={16} />
        </button>
      )}
    </div>
  )
}

export function AudienceFilterLoading() {
  const { locale } = useLocale()
  return <Skeleton className={styles.filterSlot} width={locale === 'ru' ? 140 : 102} />
}

export function AudienceColumns() {
  const { t } = useLocale()
  return (
    <div className={styles.head}>
      <span>{t('Клиент', 'Customer')}</span>
      <span>{t('Дата добавления', 'Date added')}</span>
    </div>
  )
}

const nameWidths = [134, 94, 120, 170, 104, 141, 86, 115, 149, 101, 157, 119]

export function AudienceRowsLoading() {
  const { t } = useLocale()
  return (
    <div
      role="status"
      aria-label={t('Загружаем клиентов…', 'Loading customers…')}
      className={styles.loadingRows}
    >
      {nameWidths.map((width, index) => (
        <div key={index} className={styles.row}>
          <span className={styles.person}>
            <Skeleton width={35} height={35} radius="50%" style={{ flex: 'none' }} />
            <Skeleton width={width} height={13} />
          </span>
          <span className={styles.created}>
            <Skeleton width={88} height={12} />
          </span>
        </div>
      ))}
    </div>
  )
}

export function AudienceLoading({ onMenu }: MenuProps) {
  return (
    <section className={styles.page}>
      <AudienceHeader onMenu={onMenu}>
        <Skeleton width={30} height={12} />
      </AudienceHeader>
      <div className={styles.scroll} data-loading>
        <div className={styles.content}>
          <div className={styles.controls}>
            <AudienceSearch />
            <AudienceFilterLoading />
          </div>
          <AudienceColumns />
          <AudienceRowsLoading />
        </div>
      </div>
    </section>
  )
}
