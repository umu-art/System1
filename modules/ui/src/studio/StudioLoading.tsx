import { AudienceLoading } from './audience/AudienceLoading'
import { DialogsLoading } from './dialogs/DialogsLoading'
import { Icon } from './Icon'
import { useLocale } from './locale'
import { readRoute, sections, type StudioRoute } from './routes'
import { ScenariosLoading } from './scenarios/ScenariosLoading'
import { SettingsLoading } from './settings/SettingsLoading'
import { Skeleton } from './Skeleton'
import s from './Studio.module.css'

export function SectionLoading({
  route,
  onMenu,
}: {
  route: StudioRoute | null
  onMenu?: () => void
}) {
  switch (route?.section) {
    case 'audience':
      return <AudienceLoading onMenu={onMenu} />
    case 'scenarios':
      return <ScenariosLoading editor={!!route.workflowId} onMenu={onMenu} />
    case 'settings':
      return <SettingsLoading section={route.tab} />
    default:
      return <DialogsLoading route={route ?? undefined} />
  }
}

export function PickerLoading() {
  return (
    <div className={s.picker} aria-busy="true">
      <Skeleton width={29} height={29} radius={8} />
      <span>
        <Skeleton width={82} height={12} />
      </span>
    </div>
  )
}

export default function StudioLoading({ path }: { path: string }) {
  const { t } = useLocale()
  const route = readRoute(path)
  return (
    <div
      className={s.studio}
      data-studio=""
      data-compact={window.matchMedia('(max-width: 1239px)').matches}
    >
      <aside className={s.rail} aria-hidden="true" inert>
        <div className={s.brand}>
          <span>
            <img alt="System1" height="25" src="/system1-logo.png" />
          </span>
          <button disabled>
            <Icon name="side" size={18} />
          </button>
          <button disabled>
            <Icon name="x" size={18} />
          </button>
        </div>
        <PickerLoading />
        {sections.map((section) => (
          <div className={s.item} data-last={section === 'settings'} key={section}>
            <div>
              <Skeleton width={19} height={19} />
            </div>
            <Skeleton width={76} height={13} />
          </div>
        ))}
        <div className={s.account}>
          <Skeleton width={31} height={31} radius="50%" />
          <div className={s.identity}>
            <Skeleton width={92} />
          </div>
        </div>
      </aside>
      <main className={s.main} aria-busy="true" aria-label={t('Загрузка', 'Loading')}>
        <SectionLoading route={route} />
      </main>
    </div>
  )
}
