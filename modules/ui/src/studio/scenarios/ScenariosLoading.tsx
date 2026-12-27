import { Icon } from '../Icon'
import { useLocale } from '../locale'
import { Skeleton } from '../Skeleton'
import { width, height } from './layout'
import graph from './Graph.module.css'
import css from './Scenarios.module.css'

export function ScenarioHeading({
  onMenu,
  children,
}: {
  onMenu?: () => void
  children?: React.ReactNode
}) {
  const { t } = useLocale()
  const menu = t('Меню', 'Menu')
  return (
    <header className={css.top}>
      <button
        className={css.mobile}
        onClick={onMenu}
        disabled={!onMenu}
        title={menu}
        aria-label={menu}
      >
        <Icon name="menu" />
      </button>
      <h1>{t('Сценарии', 'Workflows')}</h1>
      {children}
    </header>
  )
}

export function LibraryControls({
  search = '',
  onSearch,
}: {
  search?: string
  onSearch?: (value: string) => void
}) {
  const { t } = useLocale()
  const placeholder = t('Поиск сценариев', 'Search workflows')
  return (
    <>
      <label className={css.search}>
        <Icon name="search" size={16} />
        <input
          type="search"
          autoComplete="off"
          value={search}
          placeholder={placeholder}
          aria-label={placeholder}
          disabled={!onSearch}
          onChange={(e) => onSearch?.(e.target.value)}
        />
      </label>
      <div className={css.heading}>
        <span>{t('Название', 'Name')}</span>
        <span>{t('Когда начинается', 'When it starts')}</span>
      </div>
    </>
  )
}

export function RowLoading({ index }: { index: number }) {
  return (
    <div className={css.line} aria-hidden="true">
      <span className={css.flowTitle}>
        <Skeleton className={css.itemIcon} width={36} height={36} radius={10} />
        <span className={css.description}>
          <b>
            <Skeleton width={[90, 132, 78, 114][index % 4]} height={13} />
          </b>
          <span>
            <Skeleton width={54} height={10} />
          </span>
        </span>
      </span>
      <span className={css.trigger}>
        <Skeleton width={index % 3 === 1 ? 106 : 72} height={12} />
      </span>
    </div>
  )
}

export function TabLoading() {
  return (
    <>
      <Icon name="workflow" size={17} />
      <span className={css.pendingLabel}>
        <Skeleton width={54} height={11} />
      </span>
      <small className={css.pendingLabel}>
        <Skeleton width={42} height={9} />
      </small>
    </>
  )
}

export function GraphLoading() {
  const { t } = useLocale()
  return (
    <div className={graph.graph} role="status" aria-label={t('Загрузка графа', 'Loading graph')}>
      <div className={graph.canvas + ' ' + graph.pending}>
        <div className={graph.plane}>
          {[68, 86, 74].map((line) => (
            <div key={line} className={graph.node} style={{ width, height }}>
              <div className={graph.row}>
                <Skeleton width={24} height={24} radius={7} />
                <Skeleton width={64} height={10} />
              </div>
              <Skeleton width={line + '%'} height={13} />
              <Skeleton width="53%" height={11} style={{ marginTop: 5 }} />
            </div>
          ))}
        </div>
        <div className={graph.tools}>
          <Skeleton className={graph.icon} />
          <Skeleton className={graph.icon} />
        </div>
        <div className={graph.zoom}>
          <Skeleton className={graph.icon} />
          <Skeleton className={graph.percent} height={32} radius={9} />
          <Skeleton className={graph.icon} />
          <Skeleton className={graph.icon} />
        </div>
      </div>
    </div>
  )
}

export function ScenariosLoading({
  editor,
  onMenu,
  onBack,
}: {
  editor?: boolean
  onMenu?: () => void
  onBack?: () => void
}) {
  const { t } = useLocale()
  if (editor) {
    return (
      <section
        className={css.workspace}
        onKeyDown={(e) => {
          if (e.key === 'Escape' && !e.nativeEvent.isComposing) onBack?.()
        }}
      >
        <header className={css.editorTop}>
          <div className={css.work}>
            <button
              className={css.icon}
              onClick={onBack}
              disabled={!onBack}
              aria-label={t('Все сценарии', 'All workflows')}
            >
              <Icon name="back" />
            </button>
            <div className={css.tabs} aria-hidden="true">
              <div className={css.tab} data-active="true">
                <div className={css.choose}>
                  <TabLoading />
                </div>
                <span className={css.icon} />
              </div>
            </div>
          </div>
        </header>
        <GraphLoading />
      </section>
    )
  }
  return (
    <section className={css.workspace}>
      <ScenarioHeading onMenu={onMenu} />
      <div className={css.scroll}>
        <div className={css.library}>
          <LibraryControls />
          <div role="status" aria-label={t('Загрузка сценариев', 'Loading workflows')}>
            {[0, 1, 2, 3].map((index) => (
              <RowLoading key={index} index={index} />
            ))}
          </div>
        </div>
      </div>
    </section>
  )
}
