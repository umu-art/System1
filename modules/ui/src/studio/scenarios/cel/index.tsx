import { useId, useLayoutEffect, useMemo, useRef, useState, type KeyboardEvent } from 'react'
import { Braces, FunctionSquare } from 'lucide-react'
import type { WorkflowBlockDto } from 's1-ui-api'
import { useLocale } from '@/studio/locale'
import { inspectField } from './inspect'
import { editMessage, messageView, sourceRange, visibleCaret } from './display'
import { insertPath, type ExpressionContext, type InputMode } from './syntax'
import { Picker, useVariables, VariableSelect } from './VariablePicker'
import s from './ExpressionField.module.css'

export { inspectExpressions, type ExpressionIssue } from './inspect'
export { availableVariables } from './variables'

export type ExpressionFieldProps = {
  label: string
  value: string
  onChange: (value: string) => void
  blocks: WorkflowBlockDto[]
  blockId: string
  mode: InputMode
  context?: ExpressionContext
  assignmentIndex?: number
  multiline?: boolean
  placeholder?: string
  disabled?: boolean
  userId?: string
  serviceId?: string
  workflowId?: string
}

type TextControl = HTMLInputElement | HTMLTextAreaElement

export function ExpressionField(props: ExpressionFieldProps) {
  const {
    label,
    value,
    onChange,
    blocks,
    mode,
    context = 'value',
    multiline,
    placeholder,
    disabled,
  } = props
  const { locale, t } = useLocale()
  const fieldId = useId()
  const field = useRef<TextControl | null>(null)
  const selection = useRef<{ value: string; start: number; end: number } | null>(null)
  const priorSelection = useRef<{ value: string; start: number; end: number } | null>(null)
  const nextCaret = useRef<number | null>(null)
  const [open, setOpen] = useState(false)
  const [focused, setFocused] = useState(false)
  const variables = useVariables(props)
  const template = mode === 'template'
  const pickValue = !template && (context === 'value' || context === 'httpFile')
  const canSimplify =
    template || (pickValue && (!value || variables.some((item) => item.path === value)))
  const [source, setSource] = useState(() => !canSimplify)
  const advanced = source || !canSimplify
  const view = useMemo(
    () => (advanced ? { text: value, marks: [] } : messageView(value, variables, locale)),
    [advanced, value, variables, locale],
  )
  const issue = useMemo(
    () => (!focused && value ? inspectField(blocks, locale, value, mode, context)[0] : null),
    [blocks, locale, value, mode, context, focused],
  )
  useLayoutEffect(() => {
    if (nextCaret.current === null || open || !field.current) return
    const caret = visibleCaret(view, nextCaret.current)
    field.current.setSelectionRange(caret, caret)
    nextCaret.current = null
  }, [view, open])

  function remember(node: TextControl) {
    selection.current = {
      value,
      ...sourceRange(
        view,
        node.selectionStart ?? view.text.length,
        node.selectionEnd ?? view.text.length,
      ),
    }
  }

  function insert(path: string) {
    const range = selection.current?.value === value ? selection.current : null
    const edit = insertPath(
      value,
      mode,
      path,
      range?.start ?? value.length,
      range?.end ?? value.length,
    )
    nextCaret.current = edit.caret
    onChange(edit.value)
  }

  function copy(event: React.ClipboardEvent<TextControl>) {
    if (!view.marks.length) return
    const node = event.currentTarget
    const { start, end } = sourceRange(view, node.selectionStart ?? 0, node.selectionEnd ?? 0)
    if (start === end) return
    event.preventDefault()
    event.clipboardData.setData('text/plain', value.slice(start, end))
    if (event.type === 'cut') {
      nextCaret.current = start
      onChange(value.slice(0, start) + value.slice(end))
    }
  }

  const hint = template
    ? t(
        'Для вычислений в тексте используйте {{ формула }}.',
        'Use {{ formula }} for calculations in the message.',
      )
    : context === 'predicate' || context === 'listPredicate' || context === 'poll'
      ? t('Формула должна давать ответ «да» или «нет».', 'The formula must return yes or no.')
      : context === 'httpFile'
        ? t('Нужен текст или список текстовых значений.', 'Use text or a list of text values.')
        : t('Текстовые значения пишите в кавычках.', 'Use quotation marks for text values.')
  const help = issue?.message ?? (advanced && (focused || template) ? hint : '')
  const insertLabel = t('Вставить переменную', 'Insert variable')
  const toggleLabel = advanced
    ? template
      ? t('Вернуться к тексту', 'Back to text')
      : t('Выбрать переменную', 'Choose a variable')
    : template
      ? t('Изменить формулы', 'Edit formulas')
      : t('Ввести формулу', 'Enter formula')

  const control = {
    id: fieldId,
    ref: (node: TextControl | null) => {
      field.current = node
    },
    className: advanced ? s.expression : s.text,
    placeholder,
    disabled,
    value: view.text,
    autoComplete: 'off',
    spellCheck: false,
    'aria-invalid': issue?.severity === 'error',
    'aria-describedby': help ? fieldId + '-help' : undefined,
    'aria-keyshortcuts': 'Control+Space',
    onFocus: () => setFocused(true),
    onBlur: (event: React.FocusEvent<TextControl>) => {
      remember(event.currentTarget)
      setFocused(false)
    },
    onChange: (event: React.ChangeEvent<TextControl>) => {
      const node = event.currentTarget
      if (advanced) return onChange(node.value)
      if (!view.marks.length && !node.value.includes('}}')) return onChange(node.value)
      const previous = priorSelection.current
      priorSelection.current = null
      const edit = editMessage(
        value,
        view,
        node.value,
        node.selectionEnd ?? node.value.length,
        previous?.value === value ? previous : undefined,
      )
      nextCaret.current = edit.caret
      onChange(edit.value)
    },
    onSelect: (event: React.SyntheticEvent<TextControl>) => {
      const node = event.currentTarget
      const a = node.selectionStart ?? 0
      const b = node.selectionEnd ?? 0
      const start = view.marks.find((m) => m.start < a && a < m.end)?.start ?? a
      const end = view.marks.find((m) => m.start < b && b < m.end)?.end ?? b
      priorSelection.current = { value, start, end }
      if (start !== a || end !== b)
        node.setSelectionRange(start, end, node.selectionDirection ?? undefined)
    },
    onCut: copy,
    onCopy: copy,
    onKeyDown: (event: KeyboardEvent<TextControl>) => {
      if (!event.nativeEvent.isComposing && event.ctrlKey && event.code === 'Space') {
        event.preventDefault()
        remember(event.currentTarget)
        setOpen(true)
      }
    },
  }

  const choose = pickValue && !advanced
  return (
    <div className={s.field}>
      <div className={s.top}>
        <label htmlFor={choose ? undefined : fieldId}>{label}</label>
        <div className={s.tools}>
          {!disabled && !choose && (
            <Picker
              label={insertLabel}
              variables={variables}
              advanced={advanced}
              open={open}
              setOpen={setOpen}
              onPick={(item) => insert(item.path)}
              afterPick={(event) => {
                event.preventDefault()
                field.current?.focus({ preventScroll: true })
              }}
            >
              <button
                type="button"
                className={s.insert}
                title={insertLabel + ' · Ctrl + Space'}
                aria-label={insertLabel + ' · ' + label}
              >
                <Braces size={14} aria-hidden />
                {t('Переменная', 'Variable')}
              </button>
            </Picker>
          )}
          {!disabled && canSimplify && (!template || advanced || view.marks.length > 0) && (
            <button
              type="button"
              className={s.insert}
              aria-label={toggleLabel + ' · ' + label}
              title={toggleLabel}
              aria-pressed={advanced}
              onClick={() => {
                nextCaret.current =
                  selection.current?.value === value ? selection.current.end : value.length
                field.current?.focus({ preventScroll: true })
                setSource(!advanced)
                selection.current = null
              }}
            >
              <FunctionSquare size={14} aria-hidden />
              {template && (advanced ? t('К тексту', 'Text') : t('Формулы', 'Formulas'))}
              {!template && (advanced ? t('К выбору', 'Pick') : t('Формула', 'Formula'))}
            </button>
          )}
        </div>
      </div>
      {choose ? (
        <VariableSelect
          variables={variables}
          value={value}
          onChange={onChange}
          label={label}
          disabled={disabled}
        />
      ) : multiline || view.text.includes('\n') ? (
        <textarea rows={template ? 4 : 3} {...control} />
      ) : (
        <input type="text" {...control} />
      )}
      {help && (
        <div className={s.help} data-level={issue?.severity} id={fieldId + '-help'}>
          {help}
        </div>
      )}
    </div>
  )
}
