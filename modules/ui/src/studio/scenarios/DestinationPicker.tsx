import {
  useEffectEvent,
  useId,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
  type KeyboardEvent,
} from 'react'
import { Check, ChevronDown, Search } from 'lucide-react'
import { Popover } from 'radix-ui'
import { useDialogContainer } from '../Select'
import { useLocale } from '../locale'
import { destinationLabel } from './DestinationLabel'
import type { Step } from './workflow'
import type { Translate } from './blocks/shared'
import select from '../Select.module.css'
import s from './DestinationPicker.module.css'

export type DestinationItem = {
  id: string
  label: string
  step?: Step
  disabled?: boolean
  icon?: 'end' | 'newMessage' | 'scenario' | 'command'
  detail?: string
}
type Item = DestinationItem
export type EmptyDestination = 'end' | 'required' | 'failure' | 'fallback'

// An absent transition can mean different things to the executor.
export function emptyDestination(t: Translate, mode: EmptyDestination): Item {
  switch (mode) {
    case 'end':
      return { id: '', label: t('Завершить сценарий', 'End workflow'), icon: 'end' }
    case 'required':
      return { id: '', label: t('Выберите блок', 'Choose a block') }
    case 'failure':
      return { id: '', label: t('Остановить с ошибкой', 'Stop with an error') }
    case 'fallback':
      return { id: '', label: t('Общий переход при ошибке', 'Default error route') }
  }
}

function itemLabel(item: Item) {
  return destinationLabel(item.step, item.label, item.icon, item.detail)
}

type Props = {
  label: string
  items: Item[]
  value: string
  onChange: (value: string) => void
  disabled?: boolean
}

function normalize(text: string) {
  return text.toLowerCase().replace(/ё/g, 'е')
}

export function matchingDestinations(items: Item[], query: string) {
  const words = normalize(query.trim()).split(/\s+/)
  if (!words[0]) return items
  const result: Item[] = []
  for (const item of items) {
    const { label, step } = item
    // The label can contain a shortened preview. Match the original text too.
    const hint = step?.hint.replace(/\s+/g, ' ').trim() ?? ''
    const text = normalize(
      [label, item.detail, step?.title, step?.kindLabel, step?.type, hint].join(' '),
    )
    if (!words.every((word) => text.includes(word))) continue

    // When the match would be clipped, show the relevant passage in the menu.
    const normalized = normalize(hint)
    const match = words.map((word) => normalized.indexOf(word)).find((index) => index >= 0)
    if (step && match !== undefined && match > 18) {
      const start = hint.lastIndexOf(' ', match - 1)
      const offset = start > match - 12 ? start + 1 : match
      result.push({ ...item, step: { ...step, hint: '…' + hint.slice(offset) } })
    } else result.push(item)
  }
  return result
}

export function DestinationPicker({ label, items, value, disabled, onChange }: Props) {
  const [open, setOpen] = useState(false)
  const { dialog, findDialog } = useDialogContainer()
  const selected = items.find((item) => item.id === value)
  // Keep the same field when there is nowhere else to go, without a one-item menu.
  if (items.length === 1 && selected?.id === '' && !disabled)
    return <div data-studio-select="">{itemLabel(selected)}</div>
  return (
    <Popover.Root open={open} onOpenChange={setOpen}>
      <Popover.Trigger
        ref={findDialog}
        type="button"
        data-studio-select=""
        className={select.trigger}
        aria-label={label}
        disabled={disabled || !items.length}
        onKeyDown={(event) => {
          if (event.key !== 'ArrowDown' && event.key !== 'ArrowUp') return
          event.preventDefault()
          setOpen(true)
        }}
      >
        <span className={select.value}>{selected ? itemLabel(selected) : '—'}</span>
        <span className={select.arrow} aria-hidden>
          <ChevronDown size={15} />
        </span>
      </Popover.Trigger>
      <Popover.Portal container={dialog}>
        <Popover.Content
          className={select.surface + ' ' + s.popup}
          aria-label={label}
          sideOffset={5}
          align="start"
          collisionPadding={10}
          onEscapeKeyDown={(event) => event.stopPropagation()}
          onKeyDown={(event) => event.stopPropagation()}
        >
          <DestinationList
            label={label}
            items={items}
            value={value}
            onChange={(id) => {
              setOpen(false)
              if (id !== value) onChange(id)
            }}
          />
        </Popover.Content>
      </Popover.Portal>
    </Popover.Root>
  )
}

export function DestinationList({ label, items, value, onChange }: Props) {
  const { t } = useLocale()
  const listId = useId()
  const list = useRef<HTMLDivElement>(null)
  const [query, setQuery] = useState('')
  const [height, setHeight] = useState<number>()
  const [cursor, setCursor] = useState<string | undefined>(value)
  const rows = useMemo(() => matchingDestinations(items, query), [items, query])
  const enabled = rows.filter((item) => !item.disabled)
  const active = enabled.find((item) => item.id === cursor) ?? enabled[0]
  const optionId = (index: number) => listId + '-' + index

  function reveal(row: Item | undefined) {
    const viewport = list.current
    if (!viewport || !row) return
    const option = viewport.children[rows.indexOf(row)] as HTMLElement | undefined
    if (!option) return
    const top = option.offsetTop
    const bottom = top + option.offsetHeight
    if (top < viewport.scrollTop) viewport.scrollTop = top
    else if (bottom > viewport.scrollTop + viewport.clientHeight)
      viewport.scrollTop = bottom - viewport.clientHeight
  }

  const revealActive = useEffectEvent(() => reveal(active))
  useLayoutEffect(() => {
    if (!list.current) return
    // Radix can limit the viewport after it has measured the available space.
    const observer = new ResizeObserver(revealActive)
    observer.observe(list.current)
    revealActive()
    return () => observer.disconnect()
  }, [query, value])

  function keyDown(event: KeyboardEvent<HTMLInputElement>) {
    if (event.nativeEvent.isComposing) return
    if (event.key === 'Enter') {
      event.preventDefault()
      if (active) onChange(active.id)
      return
    }
    if (event.key !== 'ArrowDown' && event.key !== 'ArrowUp') return
    event.preventDefault()
    if (!active) return
    const delta = event.key === 'ArrowDown' ? 1 : -1
    const next = enabled[(enabled.indexOf(active) + delta + enabled.length) % enabled.length]
    setCursor(next.id)
    reveal(next)
  }

  const search = items.some((item) => item.icon === 'scenario')
    ? items.some((item) => item.step)
      ? t('Поиск по блокам и сценариям', 'Search blocks and workflows')
      : t('Поиск по сценариям', 'Search workflows')
    : t('Поиск по блокам', 'Search blocks')
  return (
    <>
      <div className={s.search}>
        <Search size={15} aria-hidden />
        <input
          role="combobox"
          aria-label={search}
          aria-autocomplete="list"
          aria-expanded
          aria-controls={listId}
          aria-activedescendant={active && optionId(rows.indexOf(active))}
          placeholder={search}
          autoComplete="off"
          value={query}
          onKeyDown={keyDown}
          onChange={(event) => {
            // Freeze the full list height so an upward-opening popover stays put.
            if (!query) {
              const above =
                list.current?.closest('[data-side]')?.getAttribute('data-side') === 'top'
              setHeight(above ? list.current?.getBoundingClientRect().height : undefined)
            }
            setQuery(event.target.value)
            setCursor(event.target.value.trim() ? undefined : value)
            if (list.current) list.current.scrollTop = 0
          }}
        />
      </div>
      <div
        ref={list}
        id={listId}
        role="listbox"
        aria-label={label}
        className={select.viewport + ' ' + s.list}
        style={query ? { height } : undefined}
      >
        {rows.map((item, index) => (
          <div
            key={item.id}
            id={optionId(index)}
            role="option"
            aria-selected={item.id === value}
            aria-disabled={item.disabled || undefined}
            data-disabled={item.disabled || undefined}
            data-highlighted={item === active || undefined}
            className={select.item}
            onPointerMove={(event) => {
              if (!item.disabled && event.pointerType === 'mouse') setCursor(item.id)
            }}
            onMouseDown={(event) => event.preventDefault()}
            onClick={() => {
              if (!item.disabled) onChange(item.id)
            }}
          >
            <span>{itemLabel(item)}</span>
            {item.id === value && (
              <span className={select.check} aria-hidden>
                <Check size={16} />
              </span>
            )}
          </div>
        ))}
        {!rows.length && (
          <div role="status" className={s.empty}>
            {t('Ничего не найдено', 'No matches')}
          </div>
        )}
      </div>
    </>
  )
}
