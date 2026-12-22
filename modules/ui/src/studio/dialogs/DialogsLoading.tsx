import { Skeleton } from '../Skeleton'
import { useLocale } from '../locale'
import type { DialogRoute } from '../routes'
import s from './Dialogs.module.css'

export function QueueLoading() {
  const { t } = useLocale()
  return (
    <div role="status" aria-label={t('Загрузка диалогов', 'Loading conversations')}>
      {[58, 43, 70, 48, 63, 54, 45, 62].map((width) => (
        <div className={s.row} key={width}>
          <Skeleton width={40} height={40} radius="50%" />
          <div className={s.summary}>
            <div className={s.nameLine}>
              <Skeleton width={width + '%'} height={13} />
              <Skeleton width={30} height={10} />
            </div>
            <PreviewLoading />
          </div>
        </div>
      ))}
    </div>
  )
}

export function PreviewLoading() {
  return (
    <span className={s.previewLoading}>
      <Skeleton width="82%" height={11} />
    </span>
  )
}

export function SubjectLoading() {
  return (
    <div className={s.subject}>
      <Skeleton width={35} height={35} radius="50%" />
      <div>
        <Skeleton width={128} />
      </div>
    </div>
  )
}

export function TimelineLoading() {
  const { t } = useLocale()
  return (
    <div
      className={s.historyLoading}
      role="status"
      aria-label={t('Загрузка сообщений', 'Loading messages')}
    >
      <Skeleton width="29%" height={40} radius={16} />
      <Skeleton width="62%" height={72} radius={16} />
      <Skeleton width="42%" height={40} radius={16} />
      <Skeleton width="50%" height={54} radius={16} />
    </div>
  )
}

export function ComposerLoading() {
  return (
    <div className={s.composerWrap} aria-hidden="true" inert>
      <div className={s.composer}>
        <div className={s.textLoading}>
          <Skeleton width="38%" height={13} />
        </div>
        <div className={s.tools}>
          <Skeleton width={32} height={32} radius="50%" />
          <Skeleton width={60} height={12} />
          <Skeleton width={32} height={32} radius="50%" style={{ marginLeft: 'auto' }} />
        </div>
      </div>
    </div>
  )
}

export function DetailLoading() {
  const { t } = useLocale()
  return (
    <aside className={s.detail} aria-busy="true">
      <header className={s.top}>
        <h2>{t('Клиент', 'Customer')}</h2>
      </header>
      <div className={s.person}>
        <Skeleton width={56} height={56} radius="50%" />
        <Skeleton width="60%" height={16} style={{ marginBlock: '13px 6px' }} />
      </div>
      <div className={s.facts}>
        <div>
          <Skeleton width={64} />
          <Skeleton width="43%" />
        </div>
      </div>
    </aside>
  )
}

export function ConversationLoading({ showCard = true }: { showCard?: boolean }) {
  return (
    <>
      <section className={s.chat}>
        <header className={s.top}>
          <SubjectLoading />
        </header>
        <TimelineLoading />
        <ComposerLoading />
      </section>
      {showCard && <DetailLoading />}
    </>
  )
}

export function DialogsLoading({ route }: { route?: DialogRoute }) {
  const { t } = useLocale()
  return (
    <div className={s.inbox} data-chat={!!(route?.dialogId || route?.clientId)}>
      <aside className={s.queue}>
        <header className={s.top}>
          <span className={s.nav} />
          <h1>{t('Диалоги', 'Dialogs')}</h1>
        </header>
        <div className={s.search}>
          <Skeleton width="62%" height={12} />
        </div>
        {(route?.clientId || route?.blocked) && (
          <div className={s.filters}>
            <Skeleton width={124} height={28} radius={14} />
          </div>
        )}
        <div className={s.list} aria-busy="true">
          <QueueLoading />
        </div>
      </aside>
      <ConversationLoading />
    </div>
  )
}
