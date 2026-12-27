import { DropdownMenu } from 'radix-ui'
import { useEffect, useLayoutEffect, useRef, useState, type PointerEvent } from 'react'
import { useLocale } from '../locale'
import { Icon } from '../Icon'
import { Skeleton } from '../Skeleton'
import { StudioLink } from '../StudioLink'
import { TabLoading } from './ScenariosLoading'
import { moveTab, tabPlacement, tabOffset } from './tabOrder'
import css from './Scenarios.module.css'
import s from './ScenarioTabs.module.css'

type Tab = { id: string; title: string; subtitle: string; trigger: string; pending: boolean }

type Drag = {
  from: number
  pointerId: number
  start: number
  scroll: number
  x: number
  frame?: number
}

function reveal(container: HTMLElement, tab: HTMLElement) {
  const left = tab.offsetLeft
  const right = left + tab.offsetWidth
  if (right > container.scrollLeft + container.clientWidth)
    container.scrollLeft = right - container.clientWidth
  if (left < container.scrollLeft) container.scrollLeft = left
}

type ScenarioTabsProps = {
  serviceId: string
  tabs: Tab[]
  rows: Tab[]
  current: string
  open: (id: string) => void
  close: (id: string) => void
  back: () => void
  create?: () => void
  reorder: (ids: string[]) => void
}

export function ScenarioTabs({
  serviceId,
  tabs,
  rows,
  current,
  open,
  close,
  back,
  create,
  reorder,
}: ScenarioTabsProps) {
  const { t } = useLocale()
  const strip = useRef<HTMLDivElement>(null)
  const selected = useRef<HTMLDivElement>(null)
  const all = t('Все сценарии', 'All workflows')
  const shortcut = t('Переместить вкладку', 'Move tab') + ' · Alt + Shift + ← / →'

  const ids = tabs.map((tab) => tab.id)
  const order = ids.join('/')
  const gesture = useRef<Drag | null>(null)
  const suppress = useRef(false)
  const focus = useRef<string | null>(null)
  const [preview, setPreview] = useState<ReturnType<typeof tabPlacement> | null>(null)
  const [status, setStatus] = useState('')
  function commit(from: number, to: number) {
    const next = moveTab(ids, from, to)
    if (next === ids) return
    const tab = tabs[from]
    focus.current = tab.id
    setStatus(tab.title + ' · ' + (to + 1) + t(' из ', ' of ') + ids.length)
    reorder(next)
  }

  function cancel() {
    const drag = gesture.current
    if (!drag) return
    if (drag.frame !== undefined) cancelAnimationFrame(drag.frame)
    gesture.current = null
    setPreview(null)
  }
  useLayoutEffect(() => {
    const el = strip.current
    if (focus.current && el) {
      const tab = el.children[ids.indexOf(focus.current)] as HTMLElement | undefined
      if (tab) {
        tab.querySelector('a')?.focus({ preventScroll: true })
        reveal(el, tab)
      }
      focus.current = null
    }
    return cancel
  }, [order])
  useEffect(() => {
    function escape(e: KeyboardEvent) {
      if (e.key !== 'Escape' || !gesture.current) return
      e.preventDefault()
      e.stopPropagation()
      suppress.current = true
      cancel()
    }
    document.addEventListener('keydown', escape, true)
    window.addEventListener('blur', cancel)
    return () => {
      document.removeEventListener('keydown', escape, true)
      window.removeEventListener('blur', cancel)
    }
  }, [])

  function begin(e: PointerEvent<HTMLDivElement>, from: number) {
    if (!e.isPrimary || e.button !== 0) return
    suppress.current = false
    const target = e.target as Element
    const el = strip.current
    if (
      !el ||
      ids.length < 2 ||
      target.closest('button') ||
      e.altKey ||
      e.metaKey ||
      e.ctrlKey ||
      e.shiftKey
    )
      return
    // On touch screens, keep horizontal swipes on the title for scrolling.
    if (e.pointerType === 'touch' && !target.closest('svg')) return
    const capture = target.closest('a') ?? e.currentTarget
    capture.setPointerCapture(e.pointerId)
    gesture.current = {
      from,
      pointerId: e.pointerId,
      start: e.clientX,
      scroll: el.scrollLeft,
      x: e.clientX,
    }
  }
  function position(drag: Drag, el: HTMLDivElement) {
    return tabPlacement(
      el.children as HTMLCollectionOf<HTMLDivElement>,
      drag.from,
      drag.x - drag.start + el.scrollLeft - drag.scroll,
    )
  }
  function draw() {
    const drag = gesture.current
    const el = strip.current
    if (!drag || !el) return
    drag.frame = undefined
    const x = drag.x - el.getBoundingClientRect().left
    const edge = Math.min(el.clientWidth / 4, 32)
    const speed = Math.max(
      -14,
      Math.min(14, Math.min(0, x - edge) + Math.max(0, x - el.clientWidth + edge)),
    )
    if (speed && el.scrollWidth > el.clientWidth) {
      const old = el.scrollLeft
      el.scrollLeft += speed
      if (old !== el.scrollLeft) drag.frame = requestAnimationFrame(draw)
    }
    setPreview(position(drag, el))
  }
  function move(e: PointerEvent<HTMLDivElement>) {
    const drag = gesture.current
    if (!drag || drag.pointerId !== e.pointerId) return
    drag.x = e.clientX
    if (!suppress.current && Math.abs(drag.x - drag.start) < 5) return
    suppress.current = true
    if (drag.frame === undefined) drag.frame = requestAnimationFrame(draw)
  }
  function end(e: PointerEvent<HTMLDivElement>) {
    const drag = gesture.current
    if (!drag || drag.pointerId !== e.pointerId) return
    drag.x = e.clientX
    if (suppress.current || Math.abs(drag.x - drag.start) >= 5) {
      suppress.current = true
      commit(drag.from, position(drag, e.currentTarget).to)
    }
    cancel()
  }

  useLayoutEffect(() => {
    const container = strip.current
    const tab = selected.current
    if (!container || !tab) return
    const align = () => reveal(container, tab)
    if (document.activeElement === document.body)
      tab.querySelector('a')?.focus({ preventScroll: true })
    align()
    const observer = new ResizeObserver(align)
    observer.observe(container)
    for (const child of container.children) observer.observe(child)
    return () => observer.disconnect()
  }, [current, tabs.length])

  useEffect(() => {
    const el = strip.current
    if (!el) return
    function scroll(event: WheelEvent) {
      if (
        !el ||
        event.ctrlKey ||
        event.metaKey ||
        Math.abs(event.deltaX) >= Math.abs(event.deltaY) ||
        el.scrollWidth <= el.clientWidth
      )
        return
      event.preventDefault()
      el.scrollLeft += event.deltaY
    }
    el.addEventListener('wheel', scroll, { passive: false })
    return () => el.removeEventListener('wheel', scroll)
  }, [])

  return (
    <div className={css.work}>
      <button className={css.icon} title={all} aria-label={all} onClick={back}>
        <Icon name="back" />
      </button>
      <div
        ref={strip}
        className={css.tabs + (preview ? ' ' + s.dragging : '')}
        onPointerMove={move}
        onPointerUp={end}
        onPointerCancel={cancel}
        onLostPointerCapture={cancel}
        onClickCapture={(event) => {
          if (!suppress.current || !event.detail) return
          event.preventDefault()
          event.stopPropagation()
          suppress.current = false
        }}
        role="group"
        aria-label={t('Открытые сценарии', 'Open workflows')}
      >
        {tabs.map((tab, index) => {
          const lifted = preview?.from === index
          const shift = tabOffset(index, preview)
          const active = tab.id === current
          const label = tab.pending
            ? t('Закрыть вкладку', 'Close tab')
            : t('Закрыть вкладку «' + tab.title + '»', 'Close tab “' + tab.title + '”')
          return (
            <div
              key={tab.id}
              className={css.tab + (ids.length > 1 ? ' ' + s.movable : '')}
              data-lifted={preview ? lifted : undefined}
              style={shift ? { transform: 'translateX(' + shift + 'px)' } : undefined}
              onPointerDown={(event) => begin(event, index)}
              data-active={active}
              ref={active ? selected : null}
            >
              <StudioLink
                serviceId={serviceId}
                route={{ section: 'scenarios', workflowId: tab.id }}
                className={css.choose}
                draggable={false}
                aria-keyshortcuts={
                  ids.length > 1 ? 'Alt+Shift+ArrowLeft Alt+Shift+ArrowRight' : undefined
                }
                onKeyDown={(event) => {
                  if (
                    !event.altKey ||
                    !event.shiftKey ||
                    event.ctrlKey ||
                    event.metaKey ||
                    gesture.current
                  )
                    return
                  if (event.key !== 'ArrowLeft' && event.key !== 'ArrowRight') return
                  event.preventDefault()
                  commit(index, index + (event.key === 'ArrowLeft' ? -1 : 1))
                }}
                title={
                  tab.pending
                    ? undefined
                    : [tab.title, tab.trigger, tab.subtitle].filter(Boolean).join(' · ') +
                      (ids.length > 1 ? '\n' + shortcut : '')
                }
                aria-label={tab.pending ? t('Загрузка сценария', 'Loading workflow') : undefined}
                aria-current={active ? 'page' : 'false'}
                onFollow={() => open(tab.id)}
              >
                {tab.pending ? (
                  <TabLoading />
                ) : (
                  <>
                    <Icon name="workflow" size={17} />
                    <span className={css.cut}>{tab.title}</span>
                    <small className={css.cut}>{tab.subtitle}</small>
                  </>
                )}
              </StudioLink>
              <button
                className={css.icon}
                title={label}
                aria-label={label}
                onClick={() => close(tab.id)}
              >
                <Icon name="x" size={15} />
              </button>
            </div>
          )
        })}
      </div>
      <span role="status" className={s.status}>
        {status}
      </span>
      <DropdownMenu.Root modal={false}>
        <ScenarioTabMenu rows={rows} current={current} open={open} create={create} />
      </DropdownMenu.Root>
    </div>
  )
}

export function ScenarioTabMenu({
  rows,
  current,
  open,
  create,
}: Pick<ScenarioTabsProps, 'rows' | 'current' | 'open' | 'create'>) {
  const { t } = useLocale()
  const more = t('Создать или открыть сценарий', 'Create or open a workflow')
  const heading = t('Сценарии', 'Workflows')
  const createLabel = t('Создать сценарий', 'Create workflow')
  return (
    <>
      <DropdownMenu.Trigger className={css.icon} title={more} aria-label={more}>
        <Icon name="plus" />
      </DropdownMenu.Trigger>
      <DropdownMenu.Content
        className={css.popover}
        aria-label={heading}
        align="start"
        sideOffset={6}
        collisionPadding={10}
        loop
        onEscapeKeyDown={(event) => event.stopPropagation()}
        onKeyDown={(event) => {
          if (event.key !== 'Tab') return
          event.preventDefault()
          const items = [
            ...event.currentTarget.querySelectorAll<HTMLElement>(
              '[role="menuitem"]:not([data-disabled])',
            ),
          ]
          if (!items.length) return
          const index = items.findIndex((item) => item === document.activeElement)
          const next = index < 0 ? (event.shiftKey ? -1 : 0) : index + (event.shiftKey ? -1 : 1)
          items.at(next % items.length)?.focus()
        }}
      >
        {rows.length > 0 && (
          <>
            <DropdownMenu.Label className={css.popTitle}>{heading}</DropdownMenu.Label>
            <div className={css.popList}>
              {rows.map((row) =>
                row.pending ? (
                  <div key={row.id} className={css.menuRow} aria-hidden="true">
                    <Icon name="workflow" size={17} />
                    <span>
                      <Skeleton width={86} height={12} />
                    </span>
                  </div>
                ) : (
                  <DropdownMenu.Item
                    key={row.id}
                    className={css.menuRow}
                    aria-current={current === row.id ? 'page' : undefined}
                    textValue={row.title}
                    onSelect={() => open(row.id)}
                  >
                    <Icon name="workflow" size={17} />
                    <span>{row.title}</span>
                    {row.id === current ? <Icon name="check" size={15} /> : <i />}
                  </DropdownMenu.Item>
                ),
              )}
            </div>
            <DropdownMenu.Separator className={s.separator} />
          </>
        )}
        <DropdownMenu.Item
          className={css.menuRow + ' ' + s.create}
          disabled={!create}
          onSelect={create}
          textValue={createLabel}
        >
          <Icon name="plus" size={17} />
          <span>{createLabel}</span>
        </DropdownMenu.Item>
      </DropdownMenu.Content>
    </>
  )
}
