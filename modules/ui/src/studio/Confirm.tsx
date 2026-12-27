import { useLayoutEffect, useState, useId, useRef } from 'react'
import { createPortal } from 'react-dom'
import { useLocale } from './locale'
import s from './Confirm.module.css'

type Decision = { title: string; description: string; action: string; proceed: () => void }

export function useConfirm() {
  const [request, ask] = useState<Decision>()
  return [
    ask,
    request ? <Confirmation request={request} close={() => ask(undefined)} /> : null,
  ] as const
}

function Confirmation({ request, close }: { request: Decision; close: () => void }) {
  const ref = useRef<HTMLDialogElement>(null)
  const id = useId()
  const { t } = useLocale()
  useLayoutEffect(() => {
    const dialog = ref.current!
    dialog.showModal()
    return () => dialog.close()
  }, [])
  return createPortal(
    <dialog
      ref={ref}
      className={s.dialog}
      aria-labelledby={id}
      aria-describedby={id + '-description'}
      onCancel={(e) => {
        e.preventDefault()
        close()
      }}
      onKeyDown={(e) => e.stopPropagation()}
      onClick={(e) => {
        e.stopPropagation()
        if (e.target === e.currentTarget) close()
      }}
    >
      <div>
        <h2 id={id}>{request.title}</h2>
        <p id={id + '-description'}>{request.description}</p>
        <footer>
          <button type="button" onClick={close}>
            {t('Отмена', 'Cancel')}
          </button>
          <button
            type="button"
            onClick={() => {
              close()
              request.proceed()
            }}
          >
            {request.action}
          </button>
        </footer>
      </div>
    </dialog>,
    document.body,
  )
}
