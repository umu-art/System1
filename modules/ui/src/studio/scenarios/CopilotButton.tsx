import { useEffect, useRef, useState } from 'react'
import { useLocale } from '../locale'
import { Zephyr } from './zephyr/Zephyr'
import { cycle } from './zephyr/motion'
import css from './Editor.module.css'
import s from './zephyr/Zephyr.module.css'

const replies = [
  {
    mood: 'review',
    ru: 'Пока не работаю. Но кивать уже умею!',
    en: 'Not on duty yet. I can nod, though!',
  },
  {
    mood: 'thinking',
    ru: 'Была мысль. Ушла по другой ветке.',
    en: 'I had a thought. It took the other branch.',
  },
  {
    mood: 'writing',
    ru: 'Пока тренирую почерк. Рук, правда, нет.',
    en: 'Still practising my handwriting. Without hands.',
  },
  {
    mood: 'asking',
    ru: 'Мне пока доверили только этот уголок.',
    en: 'So far, I’m in charge of this little corner.',
  },
] as const

export function CopilotButton({ compact }: { compact?: boolean }) {
  const { locale, t } = useLocale()
  const next = useRef(0)
  const [reply, setReply] = useState<(typeof replies)[number]>()
  useEffect(() => {
    if (!reply) return
    const timer = window.setTimeout(() => setReply(undefined), cycle * 1000)
    return () => window.clearTimeout(timer)
  }, [reply])

  return (
    <button
      className={compact ? css.inspectorPilot + ' ' + s.compact : css.pilot + ' ' + s.button}
      type="button"
      aria-label={t('Поздороваться с Зефиром', 'Say hello to Zephyr')}
      onClick={() => {
        setReply(replies[next.current])
        next.current = (next.current + 1) % replies.length
      }}
      onKeyDown={(event) => {
        if (reply && event.key === 'Escape') {
          event.stopPropagation()
          event.preventDefault()
          setReply(undefined)
        }
      }}
    >
      <Zephyr mood={reply?.mood ?? 'idle'} size={compact ? 20 : 23} />
      <span role="status" aria-live="polite" aria-atomic="true">
        {reply && <span className={s.bubble}>{reply[locale]}</span>}
      </span>
    </button>
  )
}
