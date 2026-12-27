import { useId, useRef, useState } from 'react'
import { Plus, ChevronDown } from 'lucide-react'
import { Popover } from 'radix-ui'
import { useLocale } from '@/studio/locale'
import { useVariableOptions, VariableOptions } from './VariableOptions'
import type { Variable } from './variables'
import s from './VariableMenu.module.css'
import shared from './ExpressionField.module.css'

export function VariableName({
  variables,
  label,
  value,
  onChange,
  simple,
  disabled,
  area,
  onSelectPath,
}: {
  variables: Variable[]
  label: string
  value: string
  onChange: (name: string) => void
  simple?: boolean
  disabled?: boolean
  area?: string
  onSelectPath?: (path: string) => void
}) {
  const { t } = useLocale()
  const field = useRef<HTMLInputElement | null>(null)
  const anchor = useRef<HTMLDivElement | null>(null)
  const nameId = useId()
  const listId = useId()
  const [shown, setShown] = useState(false)
  const [filter, setFilter] = useState(false)
  const [active, setActive] = useState(-1)
  const choices = variables.filter((v) => !simple || /^[A-Za-z][A-Za-z0-9_]{0,63}$/.test(v.label))
  const entries = useVariableOptions(choices, filter ? value : '')
  const matches = entries.options
  const open = !!(shown && matches.length && !disabled)
  const canCreate = !filter
  const count = matches.length + Number(canCreate)
  const selected = choices.find(
    (v) => v.label === value && (!area || v.rawReference === area + '.' + value),
  )
  const placeholder = choices.length
    ? t('Выберите или введите имя', 'Choose or enter a name')
    : t('Введите имя латиницей', 'Enter a name in Latin letters')
  const optionId = (index: number) => listId + '-' + index

  function toggle(next: boolean) {
    setShown(next)
    setFilter(false)
    setActive(-1)
  }

  function startName() {
    onChange('')
    field.current?.focus({ preventScroll: true })
    toggle(false)
  }

  function choose(item: Variable) {
    if (onSelectPath && item.rawReference) onSelectPath(item.rawReference)
    else onChange(item.label)
    field.current?.focus({ preventScroll: true })
    toggle(false)
  }

  return (
    <div className={s.name}>
      <label htmlFor={nameId}>{label}</label>
      <Popover.Root open={open} onOpenChange={toggle}>
        <Popover.Anchor asChild>
          <div className={s.input} ref={anchor}>
            <input
              ref={field}
              id={nameId}
              role="combobox"
              aria-autocomplete="list"
              aria-expanded={open}
              aria-activedescendant={
                open && active >= 0 && active < count ? optionId(active) : undefined
              }
              aria-controls={open ? listId : undefined}
              placeholder={placeholder}
              value={value}
              disabled={disabled}
              autoComplete="off"
              spellCheck={false}
              onFocus={() => toggle(true)}
              onClick={() => toggle(true)}
              onChange={(e) => {
                setFilter(true)
                setShown(true)
                setActive(-1)
                onChange(e.target.value)
                document.getElementById(listId)?.scrollTo({ top: 0 })
              }}
              onPaste={(e) => {
                const el = e.currentTarget
                if (el.selectionStart !== 0 || el.selectionEnd !== value.length) return
                const raw = e.clipboardData.getData('text/plain').trim()
                if (
                  onSelectPath &&
                  /^(input|state|dialog)\.[A-Za-z]\w*(?:\.[A-Za-z]\w*)*$/.test(raw)
                ) {
                  e.preventDefault()
                  onSelectPath(raw)
                  toggle(false)
                  return
                }
                const scope = area ?? (simple ? 'input' : choices[0]?.rawReference?.split('.')[0])
                if (!scope || !raw.startsWith(scope + '.')) return
                const name = raw.slice(scope.length + 1)
                const valid = simple
                  ? /^[A-Za-z][A-Za-z0-9_]{0,63}$/
                  : /^[A-Za-z]\w*(?:\.[A-Za-z]\w*)*$/
                if (!valid.test(name)) return
                e.preventDefault()
                onChange(name)
                toggle(false)
              }}
              onKeyDown={(e) => {
                if (e.nativeEvent.isComposing) return
                if (e.key === 'Tab') return toggle(false)
                if (e.key === 'Escape' && open) {
                  e.preventDefault()
                  e.stopPropagation()
                  toggle(false)
                } else if (e.key === 'Enter' && open) {
                  e.preventDefault()
                  e.stopPropagation()
                  if (matches[active]) choose(matches[active])
                  else if (active === matches.length && canCreate) startName()
                  else toggle(false)
                } else if ((e.key === 'ArrowDown' || e.key === 'ArrowUp') && choices.length) {
                  e.preventDefault()
                  const size = open ? count : choices.length + 1
                  if (!open) toggle(true)
                  const next =
                    e.key === 'ArrowDown'
                      ? (active + 1) % size
                      : active <= 0
                        ? size - 1
                        : active - 1
                  setActive(next)
                  document.getElementById(optionId(next))?.scrollIntoView({ block: 'nearest' })
                }
              }}
            />
            {choices.length > 0 && (
              <button
                type="button"
                className={s.expand}
                disabled={disabled}
                tabIndex={-1}
                aria-expanded={open}
                aria-label={t('Выбрать переменную', 'Choose a variable')}
                onMouseDown={(e) => e.preventDefault()}
                onClick={() => {
                  field.current?.focus()
                  toggle(!open)
                }}
              >
                <ChevronDown size={15} aria-hidden />
              </button>
            )}
          </div>
        </Popover.Anchor>
        <Popover.Portal>
          <Popover.Content
            className={shared.picker + ' ' + s.suggestions}
            role="presentation"
            sideOffset={4}
            collisionPadding={8}
            align="end"
            onOpenAutoFocus={(e) => e.preventDefault()}
            onCloseAutoFocus={(e) => e.preventDefault()}
            onInteractOutside={(e) => {
              if (anchor.current?.contains(e.target as Node)) e.preventDefault()
            }}
            onEscapeKeyDown={(e) => e.stopPropagation()}
          >
            <div className={shared.results} role="listbox" id={listId} aria-label={label}>
              <VariableOptions
                entries={entries}
                active={active}
                selected={selected?.path}
                optionId={optionId}
                setIndex={setActive}
                onPick={choose}
                writing
              />
              {canCreate && (
                <button
                  type="button"
                  role="option"
                  id={optionId(matches.length)}
                  aria-selected={active === matches.length}
                  tabIndex={-1}
                  className={shared.option + ' ' + s.create}
                  onMouseDown={(event) => event.preventDefault()}
                  onPointerMove={() => setActive(matches.length)}
                  onClick={startName}
                >
                  <Plus size={15} aria-hidden />
                  {t('Новая переменная', 'New variable')}
                </button>
              )}
            </div>
          </Popover.Content>
        </Popover.Portal>
      </Popover.Root>
    </div>
  )
}
