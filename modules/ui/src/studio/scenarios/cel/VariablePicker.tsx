import { useId, useMemo, useRef, useState, type KeyboardEvent, type ReactNode } from 'react'
import { ChevronDown, Search } from 'lucide-react'
import { Popover } from 'radix-ui'
import { useLocale } from '@/studio/locale'
import { project } from '../projection'
import { useVariableOptions, VariableOptions } from './VariableOptions'
import menu from './VariableMenu.module.css'
import { useDialogKeys } from './ServiceVariables'
import type { ExpressionFieldProps } from './index'
import { availableVariables, replyVariables, type Variable } from './variables'
import s from './ExpressionField.module.css'

export { VariableName } from './VariableName'

type Scope = Pick<ExpressionFieldProps, 'blocks' | 'blockId' | 'context' | 'assignmentIndex'>

function useAvailable(
  { blocks, blockId, context, assignmentIndex }: Scope,
  reply?: 'saveAs' | 'reply',
) {
  const { locale } = useLocale()
  const dialog = useDialogKeys()
  return useMemo(
    () =>
      reply
        ? replyVariables(blocks, locale, reply === 'saveAs', dialog)
        : availableVariables(blocks, blockId, locale, context, assignmentIndex, dialog),
    [blocks, blockId, locale, context, assignmentIndex, dialog, reply],
  )
}

export function useWritableVariables(scope: Scope, area: string) {
  const reply = area === 'saveAs' || area === 'reply' ? area : undefined
  const variables = useAvailable({ ...scope, context: 'assignment' }, reply)
  if (reply) return variables
  return variables.filter(
    (item) =>
      !item.sourceId &&
      (area === 'run'
        ? /^(input|state)\./.test(item.rawReference ?? '')
        : /^(input|state|dialog)$/.test(area) && item.rawReference?.startsWith(area + '.')),
  )
}

export function useVariables(scope: Scope) {
  const { blocks } = scope
  const variables = useAvailable(scope)
  const { locale, t } = useLocale()
  return useMemo(() => {
    if (!variables.some((v) => v.sourceId)) return variables
    const view = project(blocks, locale)
    const groups = new Map<string, Set<string>>()
    const named = variables.map((item) => {
      if (!item.sourceId) return item
      const id = view?.container.get(item.sourceId) ?? item.sourceId
      const step = view?.steps.get(id)
      if (!step) return item
      const hint = step.hint
        .replace(/\{\{[\s\S]*?\}\}|‹[^›]*›/g, '…')
        .replace(/\s+/g, ' ')
        .trim()
        .slice(0, 40)
      const stage = view?.groups.get(id)?.kind
      const type = view?.raw.get(item.sourceId)?.type
      const part =
        stage === 'checkout'
          ? type === 'create_invoice'
            ? t('Счёт', 'Invoice')
            : t('Результат', 'Outcome')
          : stage === 'web' &&
              view?.groups.get(id)?.ids.some((key) => view.raw.get(key)?.type === 'poll_http')
            ? type === 'poll_http'
              ? t('Проверка статуса', 'Status check')
              : t('Запрос', 'Request')
            : ''
      const group = [step.title, hint, part].filter(Boolean).join(' · ')
      if (!groups.has(group)) groups.set(group, new Set())
      groups.get(group)!.add(item.sourceId)
      return { ...item, group, sourceKind: step.badge ?? step.kind }
    })
    return named.map((item) => {
      const same = groups.get(item.group)
      return item.sourceId && same && same.size > 1
        ? { ...item, group: item.group + ' · ' + ([...same].indexOf(item.sourceId) + 1) }
        : item
    })
  }, [blocks, locale, variables, t])
}

type PickerProps = {
  variables: Variable[]
  onPick: (item: Variable) => void
  advanced?: boolean
  selected?: string
}

export function VariableMenu({ variables, onPick, advanced, selected }: PickerProps) {
  const { t } = useLocale()
  const listId = useId()
  const searchInput = useRef<HTMLInputElement>(null)
  const [query, setQuery] = useState('')
  const [index, setIndex] = useState(0)
  const [results, setResults] = useState(() =>
    variables.some((v) => v.path === selected && v.sourceId),
  )
  const entries = useVariableOptions(variables, query, results)
  const { grouped, options } = entries
  function resetList() {
    setIndex(0)
    document.getElementById(listId)?.scrollTo({ top: 0 })
  }
  const active = Math.min(index, options.length - 1)
  const optionId = (i: number) => listId + '-' + i

  function keyDown(event: KeyboardEvent<HTMLInputElement>) {
    if (event.nativeEvent.isComposing) return
    if (event.key === 'Enter') {
      event.preventDefault()
      if (options[active]) onPick(options[active])
    } else if (options.length && (event.key === 'ArrowDown' || event.key === 'ArrowUp')) {
      event.preventDefault()
      const delta = event.key === 'ArrowDown' ? 1 : -1
      const next = (active + delta + options.length) % options.length
      setIndex(next)
      document.getElementById(optionId(next))?.scrollIntoView({ block: 'nearest' })
    }
  }

  const search = t('Поиск по имени или блоку', 'Search by name or block')
  return (
    <>
      <div className={s.search}>
        <Search size={15} aria-hidden />
        <input
          ref={searchInput}
          role="combobox"
          aria-label={search}
          placeholder={search}
          autoComplete="off"
          aria-expanded
          aria-controls={listId}
          aria-activedescendant={active >= 0 ? optionId(active) : undefined}
          value={query}
          onChange={(event) => {
            setQuery(event.target.value)
            resetList()
          }}
          onKeyDown={keyDown}
        />
      </div>
      {grouped && (
        <div className={menu.filters} role="group" aria-label={t('Источник', 'Source')}>
          {[false, true].map((fromBlock) => (
            <button
              type="button"
              key={String(fromBlock)}
              aria-pressed={results === fromBlock}
              onClick={() => {
                setResults(fromBlock)
                resetList()
                searchInput.current?.focus({ preventScroll: true })
              }}
            >
              {fromBlock ? t('Результаты блоков', 'Block outputs') : t('Данные', 'Data')}
            </button>
          ))}
        </div>
      )}
      <div
        className={s.results}
        id={listId}
        role="listbox"
        aria-label={t('Переменные', 'Variables')}
      >
        <VariableOptions {...{ entries, selected, active, optionId, setIndex, onPick, advanced }} />
      </div>
      {!options.length && (
        <div className={s.empty} role="status">
          {t('Ничего не найдено', 'No matches')}
        </div>
      )}
    </>
  )
}

export function Picker({
  children,
  label,
  variables,
  onPick,
  advanced,
  selected,
  open,
  setOpen,
  afterPick,
}: PickerProps & {
  children: ReactNode
  label: string
  open?: boolean
  setOpen?: (open: boolean) => void
  afterPick?: (e: Event) => void
}) {
  const [shown, setShown] = useState(false)
  const toggle = setOpen ?? setShown
  return (
    <Popover.Root open={open ?? shown} onOpenChange={toggle}>
      <Popover.Trigger asChild>{children}</Popover.Trigger>
      <Popover.Portal>
        <Popover.Content
          className={s.picker}
          aria-label={label}
          sideOffset={6}
          align="end"
          collisionPadding={10}
          onEscapeKeyDown={(event) => event.stopPropagation()}
          onCloseAutoFocus={afterPick}
        >
          <VariableMenu
            selected={selected}
            variables={variables}
            advanced={advanced}
            onPick={(item) => {
              onPick(item)
              toggle(false)
            }}
          />
        </Popover.Content>
      </Popover.Portal>
    </Popover.Root>
  )
}

export function VariableSelect({
  label,
  value,
  variables,
  onChange,
  reference,
  disabled,
}: {
  label: string
  value: string
  variables: Variable[]
  onChange: (value: string, kind: Variable['kind']) => void
  reference?: boolean
  disabled?: boolean
}) {
  const { t } = useLocale()
  const select = t('Выберите переменную', 'Choose a variable')
  const visible = reference ? variables.filter((item) => item.rawReference) : variables
  const key = (item: Variable) => (reference ? item.rawReference! : item.path)
  const found = visible.find((item) => key(item) === value)
  const [manual, setManual] = useState(false)
  const direct = reference && (manual || (!!value && !found))
  return (
    <div className={s.field}>
      <Picker
        variables={visible}
        selected={found?.path}
        label={label}
        onPick={(item) => {
          setManual(false)
          onChange(key(item), item.kind)
        }}
      >
        <button
          type="button"
          className={s.select}
          disabled={disabled}
          aria-label={label + ' · ' + (found?.label ?? select)}
        >
          <span>
            {found?.label ?? select}
            {found && <small>{found.group}</small>}
          </span>
          <ChevronDown size={15} aria-hidden />
        </button>
      </Picker>
      {found?.optional && (
        <div className={s.help}>
          {found.path.startsWith('dialog')
            ? t(
                'В этом диалоге значение может быть ещё не задано.',
                'This dialog may not have a value yet.',
              )
            : t('Значение есть не всегда.', 'This value may be missing.')}
        </div>
      )}
      {reference && !disabled && (
        <details
          className={s.manual}
          open={!!direct}
          onToggle={(e) => setManual(e.currentTarget.open)}
        >
          <summary>{t('Ввести вручную', 'Enter manually')}</summary>
          <input
            className={s.expression}
            aria-label={t('Путь к значению', 'Value path')}
            value={value}
            onChange={(e) => onChange(e.target.value, 'any')}
            spellCheck={false}
            autoComplete="off"
          />
        </details>
      )}
    </div>
  )
}
