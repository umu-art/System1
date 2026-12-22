import { memo, useCallback, useEffect, useId, useLayoutEffect, useRef, useState } from 'react'
import { Icon } from '../Icon'
import { useLocale } from '../locale'
import { layout, width, height } from './layout'
import { GraphLoading } from './ScenariosLoading'
import type { Step } from './workflow'
import css from './Graph.module.css'

type Diagram = Awaited<ReturnType<typeof layout>>
type Point = { x: number; y: number }
type Camera = Point & { z: number }
type Card = Diagram['cards'][number]
type Navigate = (id: string) => void

const symbols = {
  start: ['play', '#168567', '#e1f5eb'],
  message: ['chat', '#3673b6', '#eaf2fe'],
  condition: ['fork', '#a16a16', '#fff2d9'],
  data: ['edit', '#795eb0', '#f1edfa'],
  wait: ['hist', '#637180', '#edf0f3'],
  payment: ['card', '#10815c', '#e3f5ed'],
  request: ['code', '#805ab6', '#f1eafa'],
  support: ['users', '#7051ad', '#f1ecfc'],
  component: ['workflow', '#7051ad', '#f1ecfc'],
} as const

function Grid({ x, y, z }: Camera) {
  const id = useId()
  const pitch = 18 * z * 2 ** Math.max(0, Math.ceil(Math.log2(0.6 / z)))
  const radius = Math.max(0.82, Math.min(1.35, z))
  return (
    <svg className={css.grid} width="100%" height="100%" aria-hidden>
      <defs>
        <pattern
          id={id}
          patternUnits="userSpaceOnUse"
          width={pitch}
          height={pitch}
          x={(x % pitch) - pitch / 2}
          y={(y % pitch) - pitch / 2}
        >
          <circle fill="#dce1e7" r={radius} cx={pitch / 2} cy={pitch / 2} />
        </pattern>
      </defs>
      <rect width="100%" height="100%" fill={'url(#' + id + ')'} />
    </svg>
  )
}

const Scene = memo(function Scene({
  diagram,
  selected,
  choose,
  reveal,
}: {
  diagram: Diagram
  selected: string
  choose: Navigate
  reveal: (card: Card) => void
}) {
  const id = useId()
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
          const active = selected === from || selected === to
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
        const [icon, color, background] = symbols[step.kind]
        return (
          <button
            key={step.id}
            title={step.title}
            className={css.node}
            aria-pressed={step.id === selected}
            onFocus={(event) => {
              if (event.currentTarget.matches(':focus-visible')) reveal(card)
            }}
            style={{ left: x, top: y, width, height }}
            onClick={() => choose(step.id)}
          >
            <span className={css.row}>
              <span className={css.kind} style={{ color, background }}>
                <Icon name={icon} size={15} />
              </span>
              <span>{step.kindLabel}</span>
            </span>
            <b className={css.cut}>{step.title}</b>
            <span className={css.cut}>{step.hint}</span>
          </button>
        )
      })}
      {diagram.wires.map(
        ({ label, from, to }, i) =>
          label &&
          label.x != null &&
          label.y != null && (
            <span
              key={i}
              className={css.edge}
              data-active={selected === from || selected === to}
              title={label.text}
              style={{
                left: label.x + (label.width ?? 0) / 2,
                top: label.y + (label.height ?? 0) / 2,
                maxWidth: label.width,
              }}
            >
              {label.text}
            </span>
          ),
      )}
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
        <Icon name={symbols[active.kind][0]} />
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
                <Icon name={symbols[step.kind][0]} size={17} />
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

function scale(cam: Camera, factor: number, x: number, y: number) {
  const z = Math.min(2, Math.max(Math.min(0.045, cam.z), cam.z * factor))
  return { z, x: x - ((x - cam.x) * z) / cam.z, y: y - ((y - cam.y) * z) / cam.z }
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

function useCamera(diagram: Diagram, target: Card) {
  const canvas = useRef<HTMLDivElement>(null)
  const [cam, setCam] = useState<Camera>({ x: 0, y: 0, z: 1 })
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
        return cam.z < 0.56 ||
          x < 5 ||
          y < 55 ||
          x + width * cam.z > w - 5 ||
          y + height * cam.z > h - 35
          ? centered
          : cam
      })
    },
    [diagram],
  )
  const current = useRef(target)
  useLayoutEffect(() => {
    current.current = target
    reveal(target)
  }, [target, reveal])

  useLayoutEffect(() => {
    const el = canvas.current
    if (!el) return
    let w = 0,
      h = 0
    function resize() {
      if (!el?.clientWidth || !el.clientHeight) return
      if (w === el.clientWidth && h === el.clientHeight) return
      w = el.clientWidth
      h = el.clientHeight
      setCam(home(el, diagram, current.current))
    }
    resize()
    const observer = new ResizeObserver(resize)
    observer.observe(el)
    return () => observer.disconnect()
  }, [diagram])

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
  }, [])

  const pointers = useRef(new Map<number, Point>())
  function midpoint() {
    const [a, b] = pointers.current.values()
    if (!b) return { ...a, d: 0 }
    return { x: (a.x + b.x) / 2, y: (a.y + b.y) / 2, d: Math.hypot(a.x - b.x, a.y - b.y) }
  }
  function release(e: React.PointerEvent) {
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
      pointers.current.set(e.pointerId, { x: e.clientX, y: e.clientY })
      if (!target.closest('button')) e.currentTarget.setPointerCapture(e.pointerId)
    },
    onPointerMove(e: React.PointerEvent<HTMLDivElement>) {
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
    onPointerUp: release,
    onPointerCancel: release,
    onLostPointerCapture(e: React.PointerEvent) {
      if (e.target === e.currentTarget) release(e)
    },
  }
  function zoom(factor: number) {
    const el = canvas.current
    if (el) setCam(scale(cam, factor, el.clientWidth / 2, el.clientHeight / 2))
  }
  function fit() {
    const el = canvas.current
    if (!el) return
    const w = el.clientWidth,
      h = el.clientHeight
    const z = Math.max(0.01, Math.min((h - 130) / diagram.height, (w - 40) / diagram.width, 1))
    setCam({ z, x: (w - diagram.width * z) / 2, y: (h - diagram.height * z) / 2 })
  }
  return { canvas, cam, gestures, zoom, fit, reveal }
}

function View({ diagram, steps }: { diagram: Diagram; steps: Map<string, Step> }) {
  const { t } = useLocale()
  const [selected, setSelected] = useState('')
  const [inspector, setInspector] = useState(false)
  const active = diagram.cards.find((card) => card.step.id === selected) ?? diagram.cards[0]
  const { canvas, cam, gestures, zoom, fit, reveal } = useCamera(diagram, active)
  const choose = useCallback((id: string) => {
    setSelected(id)
    setInspector(true)
  }, [])
  const settings = t('Настройки блока', 'Block settings')
  const minus = t('Уменьшить', 'Zoom out')
  const plus = t('Увеличить', 'Zoom in')
  const overview = t('Показать весь граф', 'Fit to view')
  return (
    <div
      className={css.graph}
      onKeyDown={(e) => {
        if (e.key === 'Escape' && inspector) {
          e.preventDefault()
          e.stopPropagation()
          setInspector(false)
        }
      }}
    >
      <div className={css.canvas} ref={canvas} {...gestures}>
        <Grid {...cam} />
        <div
          className={css.plane}
          style={{ transform: 'translate(' + cam.x + 'px,' + cam.y + 'px) scale(' + cam.z + ')' }}
        >
          <Scene diagram={diagram} selected={active.step.id} choose={choose} reveal={reveal} />
        </div>
        <div className={css.tools} data-tools="">
          <Search cards={diagram.cards} choose={choose} />
          {!inspector && (
            <button
              className={css.icon}
              title={settings}
              aria-label={settings}
              onClick={() => setInspector(true)}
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
            onClick={() => zoom(1 / cam.z)}
          >
            {Math.round(cam.z * 100)}%
          </button>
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

export function Graph({ steps }: { steps: Map<string, Step> }) {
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
      <p role="alert" className={css.empty}>
        {t('Граф не удалось построить', 'Couldn’t arrange the graph')}
      </p>
    )
  return <View {...scene} />
}
