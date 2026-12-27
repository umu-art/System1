import { Select as StudioSelect } from '@/studio/Select'
import { createContext, useContext, useId, useRef, type ReactNode } from 'react'
import { ArrowDown, ArrowUp, Plus, X } from 'lucide-react'
import { useLocale } from '@/studio/locale'
import type { Step } from '../workflow'
import { useScenarioItems } from '../ButtonCommand'
import { DestinationPicker, emptyDestination } from '../DestinationPicker'
import { VariableName, useWritableVariables } from '../cel/VariablePicker'
import { ExpressionField, type ExpressionFieldProps } from '../cel'
import { newMessage } from './model'
import type { Target } from './shared'
import s from './Blocks.module.css'

export type Context = Pick<
  ExpressionFieldProps,
  'blocks' | 'userId' | 'serviceId' | 'workflowId'
> & {
  originalBlocks: ExpressionFieldProps['blocks']
  targets: { id: string; label: string; step?: Step }[]
}
export const BlockContext = createContext<Context | null>(null)
function useBlock() {
  const context = useContext(BlockContext)
  if (!context) throw new Error('Missing block context')
  return context
}

export function Expression(props: Omit<ExpressionFieldProps, keyof Context>) {
  const { blocks, userId, serviceId, workflowId } = useBlock()
  return <ExpressionField {...props} {...{ blocks, userId, serviceId, workflowId }} />
}

export function Field({
  label,
  value,
  onChange,
  placeholder,
  inputMode,
  maxLength,
  hiddenLabel,
  multiline,
  readOnly,
}: {
  label: string
  value: string
  onChange: (value: string) => void
  placeholder?: string
  inputMode?: 'numeric' | 'decimal' | 'url' | 'text'
  maxLength?: number
  hiddenLabel?: boolean
  multiline?: boolean
  readOnly?: boolean
}) {
  const attrs = {
    value,
    placeholder,
    inputMode,
    maxLength,
    readOnly,
    autoComplete: 'off',
    'aria-label': label,
  }
  return (
    <label className={s.field}>
      {!hiddenLabel && <span>{label}</span>}
      {multiline ? (
        <textarea {...attrs} rows={4} onChange={(e) => onChange(e.target.value)} />
      ) : (
        <input {...attrs} onChange={(e) => onChange(e.target.value)} />
      )}
    </label>
  )
}

export function Select({
  label,
  value,
  onChange,
  children,
  renderOption,
  hiddenLabel,
}: {
  label: string
  value: string
  onChange: (value: string) => void
  children: ReactNode
  renderOption?: (value: string, label: string) => ReactNode
  hiddenLabel?: boolean
}) {
  return (
    <label className={s.field}>
      {!hiddenLabel && <span>{label}</span>}
      <StudioSelect
        renderOption={renderOption}
        aria-label={label}
        value={value}
        onChange={(e) => onChange(e.target.value)}
      >
        {children}
      </StudioSelect>
    </label>
  )
}

export function Toggle({
  checked,
  onChange,
  children,
}: {
  checked: boolean
  onChange: (checked: boolean) => void
  children: ReactNode
}) {
  return (
    <label className={s.toggle}>
      <input type="checkbox" checked={checked} onChange={(e) => onChange(e.target.checked)} />
      <span>{children}</span>
    </label>
  )
}

export function Add({ children, onClick }: { children: ReactNode; onClick: () => void }) {
  return (
    <button type="button" className={s.add} onClick={onClick}>
      <Plus size={15} /> {children}
    </button>
  )
}

export function Controls({
  label,
  up,
  down,
  remove,
}: {
  label: string
  up?: () => void
  down?: () => void
  remove?: () => void
}) {
  const { t } = useLocale()
  return (
    <div className={s.controls}>
      {up && (
        <button type="button" aria-label={label + ' · ' + t('Выше', 'Move up')} onClick={up}>
          <ArrowUp size={14} />
        </button>
      )}
      {down && (
        <button type="button" aria-label={label + ' · ' + t('Ниже', 'Move down')} onClick={down}>
          <ArrowDown size={14} />
        </button>
      )}
      {remove && (
        <button type="button" aria-label={label + ' · ' + t('Удалить', 'Remove')} onClick={remove}>
          <X size={15} />
        </button>
      )}
    </div>
  )
}

export function swap<T>(rows: T[], index: number, target: number) {
  return rows.with(index, rows[target]).with(target, rows[index])
}

export function Destination({
  label,
  value,
  onChange,
  allowMessage,
  required,
  failure,
  scenarios,
}: {
  scenarios?: {
    command?: string
    custom?: boolean
    commandsOnly?: boolean
    choose: (command: string, custom?: boolean) => void
  }
} & (
  | {
      label: string
      value: Target
      onChange: (value: string) => void
      allowMessage?: false
      required?: boolean
      failure?: boolean
    }
  | {
      label: string
      value: Target
      onChange: (value: Target) => void
      allowMessage: true
      required?: boolean
      failure?: boolean
    }
)) {
  const { targets } = useBlock()
  const catalog = useScenarioItems()
  const commands = scenarios ? catalog : []
  const { t } = useLocale()
  const inline = useId()
  const none = emptyDestination(t, required ? 'required' : failure ? 'failure' : 'end')
  const command = scenarios?.command
  const custom = {
    id: inline + '-command',
    label: t('Своя команда', 'Custom command'),
    icon: 'command' as const,
  }
  const selected = commands.find((item) => item.command === command)
  const manual = scenarios?.custom || (!!command && command !== '/' && !selected)
  const commandItem = manual ? custom : selected
  const blocks = scenarios?.commandsOnly ? [] : targets
  return (
    <div className={s.stack}>
      <div className={s.field}>
        <span>{label}</span>
        <DestinationPicker
          label={label}
          value={commandItem ? commandItem.id : typeof value === 'object' ? inline : value}
          onChange={(next) => {
            const entry = commands.find((item) => item.id === next)
            if (scenarios && next === custom.id) scenarios.choose(command || '/', true)
            else if (entry && scenarios) scenarios.choose(entry.command)
            else if (allowMessage && next === inline) onChange(newMessage())
            else onChange(next)
          }}
          items={[
            scenarios
              ? {
                  id: '',
                  label: t('Выберите действие', 'Choose an action'),
                  disabled: true,
                }
              : none,
            ...commands,
            ...(scenarios ? [custom] : []),
            ...(allowMessage && !scenarios?.commandsOnly
              ? [
                  {
                    id: inline,
                    label: t('Новое сообщение', 'New message'),
                    icon: 'newMessage' as const,
                  },
                ]
              : []),
            ...(typeof value === 'string' && value && !blocks.some((r) => r.id === value)
              ? [{ id: value, label: value, disabled: true }]
              : []),
            ...blocks,
          ]}
        />
      </div>
      {scenarios && manual && (
        <Field
          label={t('Команда', 'Command')}
          value={command ?? ''}
          maxLength={33}
          onChange={(text) => scenarios.choose(text, true)}
        />
      )}
      {allowMessage && typeof value === 'object' && (
        <Expression
          label={t('Текст сообщения', 'Message text')}
          value={value.text}
          onChange={(text) => onChange({ ...value, text })}
          blockId={value.id}
          mode="template"
          multiline
        />
      )}
    </div>
  )
}

export function Variable({
  value,
  onChange,
  blockId,
  simple = false,
  label,
}: {
  value: string
  onChange: (v: string) => void
  blockId: string
  simple?: boolean
  label?: string
}) {
  const { originalBlocks: blocks } = useBlock()
  return <VariableDestination {...{ blocks, blockId, value, onChange, simple, label }} answer />
}

export function VariableDestination({
  blocks,
  value,
  onChange,
  blockId,
  assignmentIndex,
  simple = false,
  answer = false,
  label,
}: {
  blocks: Context['blocks']
  blockId: string
  value: string
  onChange: (v: string) => void
  assignmentIndex?: number
  simple?: boolean
  answer?: boolean
  label?: string
}) {
  const { t } = useLocale()
  const name = value.slice(value.indexOf('.') + 1)
  const namespace = value.includes('.') ? value.split('.')[0] : answer ? 'input' : 'state'
  const persistent = namespace === 'dialog'
  const local = useRef(answer ? 'input' : 'state')
  const existing = useWritableVariables(
    { blocks, blockId, assignmentIndex },
    simple ? 'saveAs' : answer ? 'reply' : persistent ? 'dialog' : 'run',
  )
  // Names in input and state share the same lifetime. Distinguish paths only
  // when the user would otherwise be writing to a different value with the same name.
  const conflict =
    !persistent &&
    !simple &&
    name &&
    existing.some(
      (v) => v.rawReference !== value && !v.rawReference?.startsWith('dialog.') && v.label === name,
    )
  const title = answer
    ? t('Сохранить ответ в переменную', 'Save reply to variable')
    : t('Переменная', 'Variable')
  function choose(path: string) {
    const target = path.split('.')[0]
    if (target !== 'dialog') local.current = target
    onChange(path)
  }
  return (
    <div className={s.stack}>
      <VariableName
        area={namespace}
        simple={simple}
        variables={existing}
        value={name}
        onChange={(input) => onChange(namespace + '.' + input)}
        onSelectPath={simple ? undefined : choose}
        label={label ?? title}
      />
      {simple ? (
        <p className={s.note}>
          {t('Ответ доступен до конца запуска.', 'The reply is available until this run ends.')}
        </p>
      ) : (
        <>
          <div role="group" aria-label={t('Срок хранения', 'Keep value')} className={s.lifetime}>
            <button
              type="button"
              aria-pressed={!persistent}
              onClick={() => {
                if (persistent) choose(local.current + '.' + name)
              }}
            >
              {t('До конца запуска', 'This run only')}
            </button>
            <button
              type="button"
              aria-pressed={persistent}
              onClick={() => {
                if (!persistent) {
                  local.current = namespace
                  choose('dialog.' + name)
                }
              }}
            >
              {t('В диалоге', 'Keep in dialog')}
            </button>
          </div>
          {persistent ? (
            <p className={s.note}>
              {t(
                'Значение доступно другим сценариям и следующим запускам в этом диалоге.',
                'Other workflows and future runs in this conversation can use this value.',
              )}
            </p>
          ) : (
            conflict && (
              <Select
                label={t('В какую переменную записать', 'Which variable to update')}
                value={namespace}
                onChange={(area) => choose(area + '.' + name)}
              >
                <option value="input">{'input.' + name}</option>
                <option value="state">{'state.' + name}</option>
              </Select>
            )
          )}
        </>
      )}
    </div>
  )
}
