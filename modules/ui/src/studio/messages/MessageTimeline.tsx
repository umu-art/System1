import { useMemo } from 'react'
import type { MessageDto } from 's1-ui-api'
import { useLocale } from '@/studio/locale'
import { Skeleton } from '../Skeleton'
import { Icon } from '../Icon'
import { labels } from './copy'
import { MessageFile } from './MessageFile'
import styles from './MessageTimeline.module.css'
import { useTimelineScroll } from './useTimelineScroll'

interface MessageTimelineProps {
  serviceId?: string
  messages: MessageDto[]
  hasEarlier: boolean
  loadingEarlier: boolean
  loadEarlier: () => void
  earlierError: boolean
}

export function MessageTimeline({
  serviceId,
  messages,
  hasEarlier,
  loadingEarlier,
  loadEarlier,
  earlierError,
}: MessageTimelineProps) {
  const { locale, t } = useLocale()
  const scroll = useTimelineScroll()

  const rows = useMemo(() => {
    const year = new Date().getFullYear()
    const full = new Intl.DateTimeFormat(locale, { dateStyle: 'long' })
    const short = new Intl.DateTimeFormat(locale, { day: 'numeric', month: 'long' })
    const time = new Intl.DateTimeFormat(locale, { hour: '2-digit', minute: '2-digit' })
    let previous = ''
    return messages.map((message) => {
      const created = new Date(message.created)
      if (Number.isNaN(created.getTime())) return { message, day: null, time: null }
      const date = created.getFullYear() === year ? short.format(created) : full.format(created)
      const day = previous === date ? null : date
      previous = date
      return { message, day, time: time.format(created), timestamp: created.toISOString() }
    })
  }, [locale, messages])

  return (
    <div className={styles.root}>
      <div
        className={styles.list}
        ref={scroll.viewport}
        role="region"
        aria-label={t(...labels.history)}
        tabIndex={0}
      >
        <div className={styles.inner} ref={scroll.content}>
          {(hasEarlier || earlierError) && (
            <div className={styles.earlier}>
              {earlierError && <span role="alert">{t(...labels.earlierError)}</span>}
              <button
                type="button"
                disabled={loadingEarlier}
                onClick={() => {
                  scroll.beforePrepend()
                  loadEarlier()
                }}
              >
                <span style={{ visibility: loadingEarlier ? 'hidden' : undefined }}>
                  {earlierError ? t(...labels.retry) : t(...labels.earlier)}
                </span>
                {loadingEarlier && (
                  <span
                    className={styles.earlierLoading}
                    role="status"
                    aria-label={t(...labels.loading)}
                  >
                    <Skeleton height={12} />
                  </span>
                )}
              </button>
            </div>
          )}
          {rows.length === 0 && <p className={styles.empty}>{t(...labels.empty)}</p>}
          {rows.map(({ message, day, time, timestamp }) => {
            const outbound = message.direction === 'outbound'
            const status = outbound && message.deliveryStatus
            return (
              <div key={message.id}>
                {day && (
                  <div className={styles.day} data-day>
                    {day}
                  </div>
                )}
                <article
                  data-message=""
                  className={outbound ? styles.outbound : styles.inbound}
                  aria-label={outbound ? t(...labels.service) : t(...labels.client)}
                >
                  <div className={styles.messageBody}>
                    {(message.text || message.fileIds?.length || !message.buttons?.length) && (
                      <div className={styles.bubble}>
                        {!!message.fileIds?.length && (
                          <div className={styles.files}>
                            {message.fileIds.map((id, index) => (
                              <MessageFile
                                key={id + index}
                                id={id}
                                serviceId={serviceId ?? message.serviceId ?? ''}
                                dialogId={message.dialogId}
                              />
                            ))}
                          </div>
                        )}
                        {message.text && (
                          <div className={styles.text} dir="auto">
                            {message.text}
                          </div>
                        )}
                        {!message.text && !message.fileIds?.length && (
                          <span className={styles.missing}>{t(...labels.missing)}</span>
                        )}
                      </div>
                    )}
                    {message.buttons?.map((button, index) => (
                      <div key={index} className={styles.choice}>
                        <span dir="auto">{button.text}</span>
                        {button.url && <Icon name="arrow" size={13} />}
                      </div>
                    ))}
                  </div>
                  <div className={styles.meta}>
                    {time && <time dateTime={timestamp}>{time}</time>}
                    {status === 'sent' && (
                      <span title={t(...labels.sent)}>
                        <Icon name="check" size={13} aria-label={t(...labels.sent)} />
                      </span>
                    )}
                    {status === 'pending' && (
                      <span title={t(...labels.pending)}>
                        <Icon name="clock" size={12} aria-label={t(...labels.pending)} />
                      </span>
                    )}
                    {status === 'failed' && (
                      <span className={styles.failed}>{t(...labels.failed)}</span>
                    )}
                  </div>
                </article>
              </div>
            )
          })}
        </div>
      </div>
      <span aria-hidden="true" className={styles.dateFloat} data-visible={scroll.day.visible}>
        {scroll.day.label}
      </span>
      {scroll.showLatest && (
        <button
          type="button"
          className={styles.latest}
          aria-label={t(...labels.latest)}
          title={t(...labels.latest)}
          onClick={scroll.goToLatest}
        >
          <Icon name="up" size={16} />
        </button>
      )}
    </div>
  )
}
