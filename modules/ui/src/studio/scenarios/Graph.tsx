import { Paperclip } from 'lucide-react'
import { createCamera, gridOffset, scale, type Camera } from './camera'
import { memo, useCallback, useEffect, useId, useLayoutEffect, useRef, useState } from 'react'
import { BlockIcon } from './BlockIcon'
import { Icon } from '../Icon'
import { useLocale } from '../locale'
import { layout, width, height } from './layout'
import { GraphLoading } from './ScenariosLoading'
import type { Step } from './workflow'
import css from './Graph.module.css'

type Diagram = Awaited<ReturnType<typeof layout>>
type Point = { x: number; y: number }
type Card = Diagram['cards'][number]
type Navigate = (id: string) => void
type Multi = {
  ids: Set<string> | null
  toggle: (id: string) => void
  select: (ids: string[], append: boolean) => void
}

type Controls = {
  selected: string
  choose: Navigate
  insert?: (source: string, index: number) => void
  canInsertAfter?: (source: string) => boolean
  tools?: React.ReactNode
  readonly?: boolean
  fixedTools?: boolean
  multi?: Multi
  addLast?: (id: string) => void
}
const Scene = memo(function Scene({
  diagram,
  selected,
  choose,
  reveal,
  insert,
  canInsertAfter,
  addLast,
  fixedTools,
  multi,
}: {
  diagram: Diagram
  selected: string
  choose: Navigate
  reveal: (card: Card) => void
  insert?: Controls['insert']
  canInsertAfter?: Controls['canInsertAfter']
  addLast?: Controls['addLast']
  fixedTools?: boolean
  multi?: Multi
}) {
  const id = useId()
  const picked = (id: string) => (multi?.ids ? multi.ids.has(id) : selected === id)
  const { t } = useLocale()
  return (
    <>
      <svg className={css.wires} width="1" height="1" aria-hidden>
        <defs>
          {['plain', 'focus'].map((key) => (
            <marker
              key={key}
              id={id + key}
              viewBox="0 0 8 8"
              markerWidth="6"
              markerHeight="6"
              refX="7"
              refY="4"
              orient="auto"
            >
              <path d="M1 1 7 4 1 7Z" fill={key === 'focus' ? '#5e80a9' : '#98a7b8'} />
            </marker>
          ))}
        </defs>
        {diagram.wires.map(({ from, to, path, start }, i) => {
          const active = picked(from) || picked(to)
          const color = active ? '#5e80a9' : '#b1bcca'
          return (
            <g key={i}>
              <path
                d={path}
                stroke={color}
                strokeWidth={active ? 2 : 1.6}
                fill="none"
                markerEnd={'url(#' + id + (active ? 'focus' : 'plain') + ')'}
              />
              <circle cx={start.x} cy={start.y} r="3" stroke={color} fill="#fff" />
            </g>
          )
        })}
      </svg>
      {diagram.cards.map((card) => {
        const { step, x, y } = card
        return (
          <button
            key={step.id}
            title={[step.title, step.hint].filter(Boolean).join(' · ')}
            className={css.node}
            aria-pressed={picked(step.id)}
            data-multi={!!multi?.ids}
            onFocus={(event) => {
              if (event.currentTarget.matches(':focus-visible')) reveal(card)
            }}
            style={{ left: x, top: y, width, height }}
            onClick={(e) => {
              if (multi && (multi.ids || e.shiftKey || e.metaKey || e.ctrlKey))
                multi.toggle(step.id)
              else choose(step.id)
            }}
          >
            <span className={css.row}>
              <BlockIcon kind={step} />
              <span className={css.identity}>
                <b className={css.cut}>
                  {step.type === 'command' && step.entry
                    ? t('Запуск по команде', 'Start on command')
                    : step.title}
                </b>
                {(step.kind === 'data' || step.kind === 'condition' || step.kind === 'request') &&
                  step.kindLabel !== step.title && (
                    <small className={css.cut}>{step.kindLabel}</small>
                  )}
              </span>
              {step.attachments && (
                <span className={css.attachment} title={t('Вложения', 'Attachments')}>
                  <Paperclip size={14} role="img" aria-label={t('Вложения', 'Attachments')} />
                  {typeof step.attachments === 'number' && step.attachments > 1
                    ? step.attachments
                    : null}
                </span>
              )}
            </span>
            {step.type === 'command' && step.entry ? (
              <span className={css.command}>{step.entry}</span>
            ) : (
              step.hint && <span className={css.hintText}>{step.hint}</span>
            )}
          </button>
        )
      })}
      {addLast &&
        diagram.cards
          .filter(({ step }) => step.id === selected && !step.routes.length)
          .map(({ step, x, y }) => (
            <button
              key={'end-' + step.id}
              className={css.extend}
              style={{ left: x + width / 2, top: y + height + 8 }}
              title={t('Добавить следующий блок', 'Add next block')}
              aria-label={t('Добавить следующий блок', 'Add next block')}
              onClick={() => addLast(step.id)}
            >
              <Icon name="plus" size={16} />
            </button>
          ))}
      {diagram.wires.map(({ label, from, to, index, text }, i) => {
        const showInsert = (insert || fixedTools) && (canInsertAfter?.(from) ?? true)
        if (label?.x == null || label.y == null || (!text && !showInsert)) return null
        const style = {
          left: label.x + (label.width ?? 0) / 2,
          top: label.y + (label.height ?? 0) / 2,
          maxWidth: label.width,
        }
        const active = picked(from) || picked(to)
        const title = t('Добавить блок', 'Add block') + (text ? ' · ' + text : '')
        const name = (id: string) => {
          const step = diagram.cards.find((c) => c.step.id === id)?.step
          return step ? [step.title, step.hint?.slice(0, 42)].filter(Boolean).join(' · ') : id
        }
        return showInsert ? (
          <button
            key={i}
            className={css.edge + ' ' + css.insert}
            data-active={active}
            title={title}
            aria-label={title + ' · ' + name(from) + ' → ' + name(to)}
            style={style}
            disabled={!insert}
            onClick={() => insert?.(from, index)}
          >
            {text && <span className={css.cut}>{text}</span>}
            <Icon name="plus" size={13} />
          </button>
        ) : (
          <span key={i} className={css.edge} data-active={active} style={style}>
            {text}
          </span>
        )
      })}
    </>
  )
})

function Inspector({
  active,
  steps,
  choose,
  close,
}: {
  active: Step
  steps: Map<string, Step>
  choose: Navigate
  close: () => void
}) {
  const { t } = useLocale()
  const hide = t('Скрыть настройки', 'Hide settings')
  return (
    <aside className={css.inspector}>
      <header>
        <BlockIcon kind={active} />
        <h2>{active.kindLabel}</h2>
        <button className={css.icon} onClick={close} title={hide} aria-label={hide}>
          <Icon name="x" />
        </button>
      </header>
      <div className={css.panel} key={active.id}>
        <h2>{active.title}</h2>
        {active.invalid && (
          <p role="alert" className={css.notice}>
            {t(
              'Часть настроек или переходов недоступна',
              'Some settings or routes are unavailable',
            )}
          </p>
        )}
        {active.details.map(({ name, value }, i) => (
          <div className={css.kv} key={i}>
            <span>{name}</span>
            <span>{value}</span>
          </div>
        ))}
        <div className={css.line} />
        <h3>{t('Переходы', 'Transitions')}</h3>
        {active.routes.map(({ label, condition, target }, i) => {
          const next = steps.get(target)
          return (
            <div className={css.exit} key={i}>
              <button className={css.menurow} disabled={!next} onClick={() => choose(target)}>
                <span>
                  {(condition || active.routes.length > 1) && <small>{condition || label}</small>}
                  {next ? next.title : t('Этап недоступен', 'Step unavailable')}
                </span>
                <Icon name="r" size={14} />
              </button>
            </div>
          )
        })}
        {!active.invalid && !active.routes.length && (
          <p className={css.hint}>{t('Конец ветки', 'End of branch')}</p>
        )}
      </div>
    </aside>
  )
}

function Search({ cards, choose }: { cards: Card[]; choose: Navigate }) {
  const { t } = useLocale()
  const title = t('Найти блок', 'Find block')
  const [query, setQuery] = useState<string | null>(null)
  const wrapper = useRef<HTMLDivElement>(null)
  const trigger = useRef<HTMLButtonElement>(null)
  const open = query !== null
  useEffect(() => {
    if (!open) return
    const dismiss = (event: Event) => {
      if (!wrapper.current?.contains(event.target as Node)) setQuery(null)
    }
    document.addEventListener('pointerdown', dismiss)
    document.addEventListener('focusin', dismiss)
    return () => {
      document.removeEventListener('pointerdown', dismiss)
      document.removeEventListener('focusin', dismiss)
    }
  }, [open])
  const value = query?.trim().toLowerCase()
  const results = !value
    ? cards
    : cards.filter(({ step }) =>
        [step.title, step.kindLabel, step.hint].some((text) => text.toLowerCase().includes(value)),
      )
  function select(id: string) {
    setQuery(null)
    trigger.current?.focus()
    choose(id)
  }
  return (
    <div
      ref={wrapper}
      onKeyDown={(e) => {
        if (open && e.key === 'Escape') {
          e.stopPropagation()
          setQuery(null)
          trigger.current?.focus()
        }
      }}
    >
      <button
        className={css.icon}
        ref={trigger}
        title={title}
        aria-label={title}
        aria-expanded={open}
        onClick={() => setQuery(open ? null : '')}
      >
        <Icon name="search" />
      </button>
      {open && (
        <div className={css.popover}>
          <label className={css.search}>
            <Icon name="search" />
            <input
              autoFocus
              autoComplete="off"
              aria-label={title}
              placeholder={t('Название или текст', 'Name or text')}
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === 'Enter' && results.length) select(results[0].step.id)
              }}
            />
          </label>
          <div className={css.results}>
            {results.map(({ step }) => (
              <button key={step.id} className={css.menurow} onClick={() => select(step.id)}>
                <BlockIcon kind={step} />
                <span>
                  {step.title}
                  {step.hint && <small className={css.cut}>{step.hint}</small>}
                </span>
                <Icon name="r" size={14} />
              </button>
            ))}
            {!results.length && (
              <p className={css.empty}>{t('Блоков не найдено', 'No blocks found')}</p>
            )}
          </div>
        </div>
      )}
    </div>
  )
}

function home(area: HTMLElement, diagram: Diagram, target: Card): Camera {
  const w = area.clientWidth,
    h = area.clientHeight
  const fit = Math.min(1, (w - 50) / diagram.width, (h - 115) / diagram.height)
  if (fit >= 0.76)
    return {
      x: (w - diagram.width * fit) / 2,
      y: Math.max(61, (h - diagram.height * fit) / 2),
      z: fit,
    }
  const z = Math.min(1, Math.max(0.75, (w - 32) / 964))
  const x = w / 2 - (target.x + width / 2) * z
  const y = target.step.entry
    ? (h < 370 ? 54 : 68) - target.y * z
    : Math.min(68, Math.max(54 - target.y * z, h * 0.46 - (target.y + height / 2) * z))
  return { x, y, z }
}

function useCamera(diagram: Diagram, target: Card, multi?: Multi) {
  const origin = useRef<{ id: number; x: number; y: number; append: boolean } | undefined>(
    undefined,
  )
  const [box, setBox] = useState<{ left: number; top: number; width: number; height: number }>()
  function corners(e: React.PointerEvent<HTMLDivElement>) {
    const a = origin.current!
    const r = e.currentTarget.getBoundingClientRect()
    const x = e.clientX - r.left,
      y = e.clientY - r.top
    return {
      left: Math.min(a.x, x),
      top: Math.min(a.y, y),
      width: Math.abs(x - a.x),
      height: Math.abs(y - a.y),
    }
  }
  const canvas = useRef<HTMLDivElement>(null)
  const plane = useRef<HTMLDivElement>(null)
  const grid = useRef<HTMLDivElement>(null)
  const percent = useRef<HTMLButtonElement>(null)
  const [camera] = useState(() =>
    createCamera((cam, previous) => {
      if (!plane.current || !grid.current || !percent.current) return
      const { x, y, z } = cam
      plane.current.style.transform = 'translate3d(' + x + 'px,' + y + 'px,0) scale(' + z + ')'
      const dots = gridOffset(cam)
      grid.current.style.transform = 'translate3d(' + dots.x + 'px,' + dots.y + 'px,0)'
      if (z !== previous?.z) {
        grid.current.style.backgroundSize = dots.pitch + 'px ' + dots.pitch + 'px'
        grid.current.style.setProperty('--dot', dots.radius + 'px')
        percent.current.textContent = Math.round(z * 100) + '%'
      }
    }),
  )
  const setCam = camera.set
  useLayoutEffect(() => camera.stop, [camera])
  const reveal = useCallback(
    (card: Card) => {
      const el = canvas.current
      if (!el?.clientWidth || !el.clientHeight) return
      const w = el.clientWidth
      const h = el.clientHeight
      const centered = home(el, diagram, card)
      setCam((cam) => {
        const x = card.x * cam.z + cam.x
        const y = card.y * cam.z + cam.y
        if (cam.z < 0.56 || width * cam.z > w - 10 || height * cam.z > h - 90) return centered
        const shiftX = Math.max(16, Math.min(x, w - 18 - width * cam.z)) - x
        const shiftY = Math.max(62, Math.min(y, h - 74 - height * cam.z)) - y
        if (!shiftX && !shiftY) return cam
        return { z: cam.z, x: cam.x + shiftX, y: cam.y + shiftY }
      })
    },
    [diagram, setCam],
  )
  const current = useRef(target)
  // Pin the selected step to its screen position across relayouts.
  // Opening an inspector or editing one phrase should not reset zoom.
  const area = useRef({ w: 0, h: 0 })
  useLayoutEffect(() => {
    const previous = current.current
    current.current = target
    if (
      previous.step.id === target.step.id &&
      (previous.x !== target.x || previous.y !== target.y)
    ) {
      setCam((c) => ({
        ...c,
        x: c.x + (previous.x - target.x) * c.z,
        y: c.y + (previous.y - target.y) * c.z,
      }))
    }
    reveal(target)
    camera.flush()
  }, [target, reveal, setCam, camera])

  useLayoutEffect(() => {
    const el = canvas.current
    if (!el) return
    function resize() {
      if (!el?.clientWidth || !el.clientHeight) return
      const { w, h } = area.current
      if (w === el.clientWidth && h === el.clientHeight) return
      area.current = { w: el.clientWidth, h: el.clientHeight }
      if (!w || !h) setCam(home(el, diagram, current.current))
      else {
        // Opening the inspector should keep the same part of the canvas in view.
        const dx = (el.clientWidth - w) / 2
        setCam((cam) => ({ ...cam, x: cam.x + dx }))
        reveal(current.current)
      }
    }
    resize()
    camera.flush()
    const observer = new ResizeObserver(resize)
    observer.observe(el)
    return () => observer.disconnect()
  }, [diagram, reveal, camera, setCam])

  useEffect(() => {
    const el = canvas.current
    if (!el) return
    function wheel(e: WheelEvent) {
      if (!el || (e.target as Element).closest('[data-tools]')) return
      e.preventDefault()
      if (e.ctrlKey || e.metaKey) {
        const rect = el.getBoundingClientRect()
        setCam((cam) =>
          scale(cam, Math.exp(-e.deltaY * 0.009), e.clientX - rect.left, e.clientY - rect.top),
        )
      } else {
        const unit = e.deltaMode === 1 ? 16 : 1
        const dx = (e.shiftKey ? e.deltaY || e.deltaX : e.deltaX) * unit
        const dy = (e.shiftKey ? 0 : e.deltaY) * unit
        setCam((cam) => ({ ...cam, x: cam.x - dx, y: cam.y - dy }))
      }
    }
    el.addEventListener('wheel', wheel, { passive: false })
    return () => el.removeEventListener('wheel', wheel)
  }, [setCam])

  const pointers = useRef(new Map<number, Point>())
  function midpoint() {
    const [a, b] = pointers.current.values()
    if (!b) return { ...a, d: 0 }
    return { x: (a.x + b.x) / 2, y: (a.y + b.y) / 2, d: Math.hypot(a.x - b.x, a.y - b.y) }
  }
  function release(e: React.PointerEvent) {
    if (origin.current?.id === e.pointerId) {
      origin.current = undefined
      setBox(undefined)
    }
    pointers.current.delete(e.pointerId)
  }
  const gestures = {
    onPointerDown(e: React.PointerEvent<HTMLDivElement>) {
      const target = e.target as Element
      if (
        e.button !== 0 ||
        target.closest('[data-tools]') ||
        (target.closest('button') && e.pointerType !== 'touch')
      )
        return
      if (
        multi &&
        !target.closest('button') &&
        !origin.current &&
        (e.shiftKey || e.metaKey || e.ctrlKey || (multi.ids && e.pointerType !== 'touch'))
      ) {
        const r = e.currentTarget.getBoundingClientRect()
        e.currentTarget.setPointerCapture(e.pointerId)
        origin.current = {
          id: e.pointerId,
          x: e.clientX - r.left,
          y: e.clientY - r.top,
          append: e.shiftKey || e.ctrlKey || e.metaKey,
        }
        return
      }
      pointers.current.set(e.pointerId, { x: e.clientX, y: e.clientY })
      if (!target.closest('button')) e.currentTarget.setPointerCapture(e.pointerId)
    },
    onPointerMove(e: React.PointerEvent<HTMLDivElement>) {
      if (origin.current?.id === e.pointerId) {
        setBox(corners(e))
        return
      }
      const from = pointers.current.get(e.pointerId)
      if (!from) return
      const el = e.currentTarget
      if (!el.hasPointerCapture(e.pointerId)) {
        if (pointers.current.size === 1 && Math.hypot(e.clientX - from.x, e.clientY - from.y) < 4)
          return
        el.setPointerCapture(e.pointerId)
      }
      const old = midpoint()
      pointers.current.set(e.pointerId, { x: e.clientX, y: e.clientY })
      const { x, y, d } = midpoint()
      const rect = d ? el.getBoundingClientRect() : null
      setCam((cam) => {
        const pan = { x: cam.x + x - old.x, y: cam.y + y - old.y, z: cam.z }
        return rect && old.d ? scale(pan, d / old.d, x - rect.left, y - rect.top) : pan
      })
    },
    onPointerUp(e: React.PointerEvent<HTMLDivElement>) {
      if (origin.current?.id === e.pointerId && multi) {
        const a = corners(e)
        const cam = camera.get()
        const matches = diagram.cards.filter((c) => {
          const x = c.x * cam.z + cam.x,
            y = c.y * cam.z + cam.y
          return (
            x <= a.left + a.width &&
            x + width * cam.z >= a.left &&
            y <= a.top + a.height &&
            y + height * cam.z >= a.top
          )
        })
        multi.select(
          matches.map((c) => c.step.id),
          origin.current.append,
        )
      }
      release(e)
    },
    onPointerCancel: release,
    onLostPointerCapture(e: React.PointerEvent) {
      if (e.target === e.currentTarget) release(e)
    },
  }
  function zoom(factor?: number) {
    const el = canvas.current
    if (el)
      setCam((cam) => scale(cam, factor ?? 1 / cam.z, el.clientWidth / 2, el.clientHeight / 2))
  }
  function fit() {
    const el = canvas.current
    if (!el) return
    const w = el.clientWidth,
      h = el.clientHeight
    const z = Math.max(0.01, Math.min((h - 130) / diagram.height, (w - 40) / diagram.width, 1))
    setCam({ z, x: (w - diagram.width * z) / 2, y: (h - diagram.height * z) / 2 })
  }
  return { canvas, plane, grid, percent, gestures, zoom, fit, reveal, box }
}

function View({
  diagram,
  steps,
  controls,
  busy,
}: {
  diagram: Diagram
  steps: Map<string, Step>
  controls?: Controls
  busy: boolean
}) {
  const { t } = useLocale()
  const [selected, setSelected] = useState('')
  const [inspector, setInspector] = useState(false)
  const active =
    diagram.cards.find(
      (card) =>
        card.step.id ===
        (controls?.readonly && inspector ? selected : (controls?.selected ?? selected)),
    ) ?? diagram.cards[0]
  const { canvas, plane, grid, percent, gestures, zoom, fit, reveal, box } = useCamera(
    diagram,
    active,
    controls?.multi,
  )
  const inspect = useCallback((id: string) => {
    setSelected(id)
    setInspector(true)
  }, [])
  const choose = controls?.readonly ? inspect : (controls?.choose ?? inspect)
  useLayoutEffect(() => {
    setInspector(false)
  }, [controls?.readonly])
  const settings = t('Настройки блока', 'Block settings')
  const minus = t('Уменьшить', 'Zoom out')
  const plus = t('Увеличить', 'Zoom in')
  const overview = t('Показать весь граф', 'Fit to view')
  return (
    <div
      className={css.graph}
      inert={busy}
      onKeyDown={(e) => {
        if (e.key === 'Escape' && inspector) {
          e.preventDefault()
          e.stopPropagation()
          setInspector(false)
        }
      }}
    >
      <div className={css.canvas} ref={canvas} {...gestures}>
        <div aria-hidden className={css.grid} ref={grid} />
        <div className={css.plane} ref={plane}>
          <Scene
            diagram={diagram}
            selected={active.step.id}
            choose={choose}
            reveal={reveal}
            insert={controls?.insert}
            canInsertAfter={controls?.canInsertAfter}
            addLast={controls?.addLast}
            multi={controls?.multi}
            fixedTools={controls?.fixedTools}
          />
        </div>
        {box && <div aria-hidden className={css.box} style={box} />}
        <div className={css.tools} data-tools="">
          <Search cards={diagram.cards} choose={choose} />
          {controls?.tools}
          {!controls && !inspector && (
            <button
              className={css.icon}
              title={settings}
              aria-label={settings}
              onClick={() => choose(active.step.id)}
            >
              <Icon name="side" />
            </button>
          )}
        </div>
        <div className={css.zoom} data-tools="">
          <button
            className={css.icon}
            title={minus}
            aria-label={minus}
            onClick={() => zoom(1 / 1.2)}
          >
            <Icon name="minus" />
          </button>
          <button
            className={css.percent}
            title={t('Масштаб 100 %', 'Zoom to 100%')}
            ref={percent}
            onClick={() => zoom()}
          />
          <button className={css.icon} title={plus} aria-label={plus} onClick={() => zoom(1.2)}>
            <Icon name="plus" />
          </button>
          <button className={css.icon} title={overview} aria-label={overview} onClick={fit}>
            <Icon name="fit" />
          </button>
        </div>
      </div>
      {inspector && (
        <Inspector
          active={active.step}
          steps={steps}
          choose={choose}
          close={() => setInspector(false)}
        />
      )}
    </div>
  )
}

export function Graph({ steps, controls }: { steps: Map<string, Step>; controls?: Controls }) {
  const { t } = useLocale()
  // Keep the graph and its inspector on the same snapshot while arranging updated steps.
  const [scene, setScene] = useState<{ diagram: Diagram; steps: Map<string, Step> } | null>()
  useEffect(() => {
    let disposed = false
    setScene((current) => current ?? undefined)
    layout(steps).then(
      (result) => {
        if (!disposed) setScene({ diagram: result, steps })
      },
      () => {
        if (!disposed) setScene(null)
      },
    )
    return () => {
      disposed = true
    }
  }, [steps])
  if (scene === undefined) return <GraphLoading />
  if (!scene?.diagram.cards.length)
    return (
      <div className={css.fallback}>
        <p role="alert">{t('Граф не удалось построить', 'Couldn’t arrange the graph')}</p>
        {controls &&
          [...steps.values()].map((step) => (
            <button
              key={step.id}
              aria-pressed={controls.selected === step.id}
              onClick={() => controls.choose(step.id)}
            >
              <b>{step.title}</b> {step.hint}
            </button>
          ))}
      </div>
    )
  return <View {...scene} busy={scene.steps !== steps} controls={controls} />
}
