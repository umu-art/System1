import { ButtonCommand } from './ButtonCommand'
import { Attachments } from './attachments'
import { attachmentProblem } from './attachments/model'
import { filterTargets } from './routing'
import { useLayoutEffect, useRef, useState } from 'react'
import { ArrowUp, Plus, X } from 'lucide-react'
import type { WorkflowBlockDto as Block } from 's1-ui-api'
import { useLocale } from '@/studio/locale'
import { Literal, writable, readable } from './Literal'
import { ExpressionField, inspectExpressions } from './cel'
import { AssignmentFields, More } from './AssignmentFields'
import { assignmentError } from './assignment'
import { Branch, conditionProblem } from './cel/Branch'
import { targetItems } from './DestinationLabel'
import { DestinationPicker, emptyDestination, type EmptyDestination } from './DestinationPicker'
import { VariableDestination } from './blocks/fields'
import {
  commandPattern,
  createBlock,
  metadata,
  newId,
  ports,
  redirect,
  savePattern,
  type ComponentPorts,
  type GraphData,
  type Meta,
} from './lifecycle'
import { readGraph, type Step } from './workflow'
import css from './Editor.module.css'

type Context = { userId: string; serviceId: string; workflowId: string }
export type InputBuffer = { meta: Meta; replies: Record<string, string> }
type Props = Context & {
  resume?: InputBuffer
  capture: (value: InputBuffer) => void
  block: Block
  blocks: GraphData
  options: Map<string, Step>
  componentPorts?: ComponentPorts
  onApply: (blocks: GraphData) => void
  onNext?: () => void
  onCancel: () => void
  onDirtyChange: (dirty: boolean) => void
}
export type BasicKind = 'command' | 'wait_message' | 'send_message' | 'condition' | 'set'
function comparison(next = '') {
  return { ref: '', predicate: 'eq', value: '', next }
}

export function initial(type: BasicKind, id: string, target?: string, entry = false) {
  const next = target ? { next: target } : {}
  switch (type) {
    case 'command':
      return createBlock(type, id, { scope: entry ? 'entry' : 'run', command: '/', ...next })
    case 'wait_message':
      return createBlock(type, id, { scope: entry ? 'entry' : 'run', ...next })
    case 'send_message':
      return createBlock(type, id, { text: '', ...next })
    case 'condition':
      return createBlock(type, id, { cases: [comparison()], default: target ?? '' })
    case 'set':
      return createBlock(type, id, { assign: [{ op: 'set', var: 'state.', value: '' }], ...next })
  }
}

export function titleOf(step: Step) {
  const value = step.hint.replace(/\s+/g, ' ').trim()
  const hint = value.length > 48 ? value.slice(0, 47).trimEnd() + '…' : value
  return step.title + (hint ? ' · ' + hint : '')
}
export function Target({
  options,
  value,
  label,
  empty,
  onChange,
}: {
  options: Map<string, Step>
  value: string
  label: string
  empty: EmptyDestination
  onChange: (v: string) => void
}) {
  const { t } = useLocale()
  const items = targetItems(options)
  return (
    <div className={css.field}>
      <span>{label}</span>
      <DestinationPicker
        label={label}
        disabled={empty === 'required' && !items.length && !value}
        value={value}
        onChange={onChange}
        items={[
          emptyDestination(t, empty),
          ...(value && !options.has(value)
            ? [
                {
                  id: value,
                  label: t('Шаг за пределами списка', 'Step outside the list') + ' · ' + value,
                  disabled: true,
                },
              ]
            : []),
          ...items,
        ]}
      />
    </div>
  )
}
function inputText(x: unknown) {
  return typeof x === 'string' || typeof x === 'number' ? String(x) : ''
}
function rows(x: unknown): Meta[] {
  return Array.isArray(x) ? x : []
}
export function Primitive({
  block,
  blocks,
  options,
  componentPorts,
  resume,
  capture,
  userId,
  serviceId,
  workflowId,
  onApply,
  onNext,
  onCancel,
  onDirtyChange,
}: Props) {
  const { locale, t } = useLocale()
  const [order, setOrder] = useState(0)
  const [error, setError] = useState('')
  const [m, set] = useState(() => resume?.meta ?? metadata(block))
  const [replies, setReplies] = useState<Record<string, string>>(resume?.replies ?? {})
  const observe = useRef(capture)
  useLayoutEffect(() => {
    observe.current = capture
  }, [capture])
  useLayoutEffect(() => {
    observe.current({ meta: m, replies })
  }, [m, replies])
  const [uploading, setUploading] = useState(false)
  const type = block.type
  const current = createBlock(type, block.id, m)
  const isLiteral = type === 'set_value' || type === 'add_value'
  const preview = blocks.some((b) => b.id === block.id)
    ? blocks.map((b) => (b.id === block.id ? current : b))
    : [...blocks, current]
  const info = readGraph([current], locale)?.get(block.id)
  const destinations = filterTargets(preview, block.id, options)
  const scope = { userId, serviceId, workflowId, blockId: block.id, blocks: preview }
  function change(next: Meta) {
    setError('')
    set(next)
    onDirtyChange(true)
  }
  function updateReply(key: string, text: string) {
    setError('')
    setReplies({ ...replies, [key]: text })
    onDirtyChange(true)
  }
  function setKey(k: string, value: unknown) {
    const next = { ...m }
    if (value === undefined) delete next[k]
    else next[k] = value
    change(next)
  }
  function list(key: string, items: Meta[]) {
    setKey(key, items.length ? items : undefined)
  }
  function update(key: string, index: number, patch: Meta) {
    list(
      key,
      rows(m[key]).map((r, i) => (index === i ? { ...r, ...patch } : r)),
    )
  }
  function controls(key: string, index: number, min: number) {
    const values = rows(m[key])
    return (
      <span className={css.row}>
        {index > 0 && (
          <button
            className={css.icon}
            title={t('Поднять', 'Move up')}
            onClick={() => {
              const next = [...values]
              next[index - 1] = values[index]
              next[index] = values[index - 1]
              if (key === 'assign') setOrder((n) => n + 1)
              if (key === 'cases') {
                const a = JSON.stringify(['cases', index, 'next']),
                  b = JSON.stringify(['cases', index - 1, 'next'])
                setReplies({ ...replies, [a]: replies[b], [b]: replies[a] })
              }
              list(key, next)
            }}
          >
            <ArrowUp size={14} />
          </button>
        )}
        {values.length > min && (
          <button
            className={css.icon}
            title={t('Убрать', 'Remove')}
            onClick={() => {
              if (key === 'assign') setOrder((n) => n + 1)
              if (key === 'cases') {
                const result = { ...replies }
                for (let j = index; j < values.length; j++)
                  result[JSON.stringify(['cases', j, 'next'])] =
                    replies[JSON.stringify(['cases', j + 1, 'next'])]
                setReplies(result)
              }
              list(
                key,
                values.filter((_, i) => i !== index),
              )
            }}
          >
            <X size={14} />
          </button>
        )}
      </span>
    )
  }
  const cases = rows(m.cases),
    buttons = rows(m.buttons),
    assign = rows(m.assign)
  const textLabel = t('Текст сообщения', 'Message text')
  const isEntry = m.scope === 'entry'
  const routes = ports(current, locale, true, componentPorts)
  function submit() {
    if (type === 'command' && !commandPattern.test(inputText(m.command)))
      return setError(
        t(
          'После / укажите от 1 до 32 строчных латинских букв, цифр или знаков _.',
          'Use / followed by 1–32 lowercase letters, digits or underscores.',
        ),
      )
    if (type === 'wait_message' && m.saveAs && !savePattern.test(inputText(m.saveAs)))
      return setError(
        t(
          'Имя начинается с латинской буквы. Допустимы до 64 букв, цифр и знаков _.',
          'Start with a letter. Use up to 64 letters, digits and underscores.',
        ),
      )
    if (type === 'send_message') {
      const problem = attachmentProblem(m, locale)
      if (problem) return setError(problem)
      if (!m.fileIds && !m.media && !m.text)
        return setError(t('Добавьте текст или файл.', 'Add text or a file.'))
      if (
        buttons.some(
          (b) =>
            !inputText(b.text).trim() ||
            ('command' in b && !commandPattern.test(inputText(b.command))),
        )
      )
        return setError(
          t('Проверьте подпись и команду кнопки.', 'Check each button label and command.'),
        )
    }
    if (isLiteral && !writable.test(inputText(m.ref)))
      return setError(
        t(
          'Имя переменной должно начинаться с латинской буквы.',
          'Start the variable name with a letter A–Z.',
        ),
      )
    if (type === 'poll_http' && !inputText(m.success_when).trim())
      return setError(t('Заполните условие готовности.', 'Enter the success condition.'))
    const values = [
      ...(isLiteral ? [m.value] : []),
      ...(type === 'send_message' ? [m.text] : []),
      ...(type === 'wait_payment' ? [m.paymentId] : []),
      ...cases.map((c) => c.value),
    ]
    if (
      values.some(
        (v) =>
          (typeof v === 'number' && !Number.isFinite(v)) ||
          (v && typeof v === 'object' && !readable.test(inputText((v as Meta).ref))),
      )
    )
      return setError(
        t('Выберите переменную или введите число.', 'Choose a variable or enter a number.'),
      )
    if (
      cases.some(
        (c) =>
          'predicate' in c &&
          (!readable.test(inputText(c.ref)) ||
            ((c.predicate !== 'eq' || c.transform === 'length') && typeof c.value !== 'number') ||
            (c.transform === 'length' && (!Number.isInteger(c.value) || Number(c.value) < 0))),
      )
    )
      return setError(
        t(
          'Выберите переменную и значение для сравнения.',
          'Choose a variable and a value to compare.',
        ),
      )
    if (type === 'condition') {
      const issue = cases.map((c) => conditionProblem(c, locale)).find(Boolean)
      if (issue) return setError(issue)
    }
    if (type === 'set') {
      if (!assign.length || assign.length > 256)
        return setError(
          t(
            'В блоке должно быть от 1 до 256 изменений.',
            'A block must have between 1 and 256 changes.',
          ),
        )
      function describe(index: number, problem: string) {
        return assign.length === 1
          ? problem
          : t(`Изменение ${index + 1}. ${problem}`, `Change ${index + 1}. ${problem}`)
      }
      for (const [index, row] of assign.entries()) {
        const problem = assignmentError(row, locale)
        if (problem) return setError(describe(index, problem))
      }
      const issue = inspectExpressions(preview, locale).find(
        (issue) => issue.blockId === block.id && issue.severity === 'error',
      )
      if (issue) {
        const match = /^assign\[(\d+)\]/.exec(issue.field)
        return setError(match ? describe(Number(match[1]), issue.message) : issue.message)
      }
    }
    let result = [current]
    const extra: GraphData = []
    for (const edge of routes) {
      if (edge.target) continue
      const reply = replies[JSON.stringify(edge.path)]
      if (reply !== undefined) {
        if (!reply.trim())
          return setError(
            t('Введите сообщение после перехода.', 'Enter the message for this path.'),
          )
        const next = newId('message')
        extra.push(createBlock('send_message', next, { text: reply }))
        result = redirect(result, edge, next)
      } else if (type === 'condition' || type === 'wait_payment')
        return setError(t('Укажите, куда ведёт каждая ветка.', 'Choose where each branch leads.'))
    }
    onApply([...result, ...extra])
  }
  return (
    <div className={css.form + ' ' + css.editForm}>
      {type === 'command' && (
        <>
          <label className={css.field}>
            {isEntry
              ? t('Команда запуска', 'Start command')
              : t('Дождаться команды', 'Wait for command')}
            <input
              autoFocus
              autoComplete="off"
              spellCheck={false}
              maxLength={33}
              value={inputText(m.command)}
              onChange={(e) => setKey('command', e.target.value)}
            />
          </label>
          <p className={css.note}>
            {isEntry
              ? t(
                  'Когда клиент отправит команду, начнётся новый запуск сценария.',
                  'Sending this command starts a new workflow run.',
                )
              : t(
                  'Сценарий продолжится, когда клиент отправит эту команду.',
                  'The workflow will continue when the customer sends this command.',
                )}
          </p>
        </>
      )}
      {type === 'wait_message' && (
        <>
          {isEntry && (
            <p className={css.note}>
              {t(
                'Первое входящее сообщение сразу станет ответом. У сервиса может быть один такой вход.',
                'The first message is the reply. A service can have one such entry.',
              )}
            </p>
          )}
          <VariableDestination
            {...scope}
            blocks={blocks}
            value={'input.' + inputText(m.saveAs)}
            simple
            answer
            onChange={(path) => setKey('saveAs', path.slice(6) || undefined)}
          />
          <details className={css.disclosure}>
            <summary>{t('Настройки ожидания', 'Wait settings')}</summary>
            <label className={css.field}>
              {t('Приоритет', 'Priority')}
              <input
                type="number"
                min="0"
                step="1"
                value={Number(m.priority ?? 0)}
                onChange={(e) => {
                  if (e.currentTarget.validity.valid)
                    setKey('priority', Number(e.currentTarget.value))
                }}
              />
            </label>
            <label className={css.check}>
              <input
                type="checkbox"
                checked={m.resetAfterReceive !== false}
                onChange={(e) => setKey('resetAfterReceive', e.target.checked)}
              />
              {t('Закрыть после первого ответа', 'Close after first reply')}
            </label>
          </details>
        </>
      )}
      {isLiteral && (
        <div className={css.group}>
          <VariableDestination
            {...scope}
            value={inputText(m.ref)}
            onChange={(value) => setKey('ref', value)}
          />
          <Literal
            {...scope}
            value={m.value}
            mode={type === 'add_value' ? 'number' : 'scalar'}
            label={t('Значение', 'Value')}
            onChange={(value) => setKey('value', value)}
          />
        </div>
      )}
      {type === 'wait_payment' && (
        <Literal
          {...scope}
          value={m.paymentId}
          mode="text"
          label={t('Идентификатор платежа', 'Payment ID')}
          onChange={(value) => setKey('paymentId', value)}
        />
      )}
      {type === 'send_message' && (
        <>
          {!m.media &&
            (typeof m.text === 'object' && m.text ? (
              <Literal
                {...scope}
                label={textLabel}
                value={m.text}
                mode="ref"
                onChange={(value) => setKey('text', value)}
              />
            ) : m.syntaxVersion === 1 ? (
              <label className={css.field}>
                {textLabel}
                <textarea
                  value={inputText(m.text)}
                  onChange={(e) => setKey('text', e.target.value || undefined)}
                />
              </label>
            ) : (
              <ExpressionField
                {...scope}
                mode="template"
                label={textLabel}
                multiline
                value={inputText(m.text)}
                onChange={(value) => setKey('text', value || undefined)}
              />
            ))}
          <Attachments {...scope} value={m} onChange={change} onBusyChange={setUploading} />
          {buttons.map((button, i) => (
            <div className={css.group} key={i}>
              <div className={css.between}>
                <b>
                  {t('Кнопка', 'Button')} {i + 1}
                </b>
                {controls('buttons', i, 0)}
              </div>
              <label className={css.field}>
                {t('Подпись', 'Label')}
                <input
                  value={inputText(button.text)}
                  onChange={(e) => update('buttons', i, { text: e.target.value })}
                />
              </label>
              {'command' in button ? (
                <ButtonCommand
                  value={inputText(button.command)}
                  onChange={(command) => update('buttons', i, { command })}
                />
              ) : (
                <small>{t('Открывает ссылку', 'Opens a link')}</small>
              )}
            </div>
          ))}
          <button
            className={css.link}
            onClick={() => list('buttons', [...buttons, { text: '', command: '/' }])}
          >
            <Plus size={15} />
            {t('Кнопка с командой', 'Command button')}
          </button>
          {!!buttons.length && (
            <small>
              {t(
                'Команда отправится боту. Для ответа в этом же сценарии нужен шаг ожидания.',
                'The command goes to the bot. Add a wait step to handle it in this run.',
              )}
            </small>
          )}
        </>
      )}
      {type === 'set' && (
        <>
          {assign.map((a, i) => (
            <div key={order + '-' + i} className={css.group}>
              {assign.length > 1 && (
                <div className={css.between}>
                  <b>
                    {t('Изменение', 'Change')} {i + 1}
                  </b>
                  {controls('assign', i, 1)}
                </div>
              )}
              <AssignmentFields
                key={String(a.op)}
                scope={{ ...scope, assignmentIndex: i }}
                row={a}
                change={(row) => list('assign', assign.with(i, row))}
              />
            </div>
          ))}
          {assign.length < 256 && (
            <button
              type="button"
              className={css.secondary}
              onClick={() => list('assign', [...assign, { var: 'state.', op: 'set', value: '' }])}
            >
              <Plus size={15} />
              {t('Ещё изменение', 'Add change')}
            </button>
          )}
        </>
      )}
      {type === 'poll_http' && (
        <div className={css.group}>
          {['success_when', 'failure_when'].map((k) => (
            <ExpressionField
              key={k}
              {...scope}
              mode="expression"
              context="poll"
              label={
                k === 'success_when'
                  ? t('Когда готово', 'When ready')
                  : t('Когда остановиться с ошибкой', 'When to fail')
              }
              value={inputText(m[k])}
              onChange={(value) => setKey(k, value || undefined)}
            />
          ))}
        </div>
      )}
      {![
        'condition',
        'send_message',
        'command',
        'wait_message',
        'set',
        'set_value',
        'add_value',
        'wait_payment',
        'poll_http',
      ].includes(type) &&
        info?.details.map((d, i) => (
          <div className={css.field} key={i}>
            <small>{d.name}</small>
            <span>{d.value}</span>
          </div>
        ))}
      {routes.map((edge) => {
        if (type === 'set' && edge.path[0] !== 'next') return null
        const isBranch = edge.path[0] === 'cases'
        const branch = isBranch ? cases[Number(edge.path[1])] : undefined
        const k = JSON.stringify(edge.path)
        const required =
          type === 'wait_payment' ||
          type === 'condition' ||
          type === 'wait_message' ||
          type === 'command'
        const failure =
          edge.path[0] === 'onError' ||
          ((type === 'http' || type === 'poll_http') &&
            (edge.path[1] === 'error' || edge.path[1] === 'timeout'))
        const fallback = type === 'http' && m.onError
        const destination = (
          <>
            <Target
              options={destinations}
              label={
                type === 'condition'
                  ? branch
                    ? t('Тогда', 'Then')
                    : t('Перейти к', 'Go to')
                  : edge.label
              }
              empty={required ? 'required' : failure ? (fallback ? 'fallback' : 'failure') : 'end'}
              value={edge.target}
              onChange={(value) => {
                if (branch) {
                  update('cases', Number(edge.path[1]), { next: value })
                } else if (edge.path.length === 1) {
                  setKey(String(edge.path[0]), value || undefined)
                } else {
                  change(metadata(redirect([current], edge, value)[0]))
                }
              }}
            />
            {onNext && !edge.target && edge.path[0] === 'next' ? (
              <button className={css.secondary} onClick={onNext}>
                <Plus size={15} />
                {t('Добавить следующий блок', 'Add next block')}
              </button>
            ) : (
              !edge.target &&
              required &&
              (replies[k] === undefined ? (
                <button className={css.link} onClick={() => updateReply(k, '')}>
                  <Plus size={15} />
                  {t('Новое сообщение', 'New message')}
                </button>
              ) : (
                <label className={css.field}>
                  {textLabel}
                  <textarea value={replies[k]} onChange={(e) => updateReply(k, e.target.value)} />
                </label>
              ))
            )}
          </>
        )
        if (type === 'condition')
          return (
            <Branch
              key={k}
              blocks={preview}
              blockId={block.id}
              value={branch}
              index={branch ? Number(edge.path[1]) : cases.length}
              count={cases.length}
              controls={branch ? controls('cases', Number(edge.path[1]), 1) : null}
              onAdd={() => list('cases', [...cases, comparison()])}
              change={(next) => list('cases', cases.with(Number(edge.path[1]), next))}
            >
              {destination}
            </Branch>
          )
        return (
          <div className={css.chunk} key={k}>
            {destination}
          </div>
        )
      })}
      {type === 'set' && (
        <More
          label={t('Условия и ошибки', 'Conditions and errors')}
          configured={!!(m.expect || m.conflict || m.invalid)}
        >
          <ExpressionField
            {...scope}
            label={t('Применить все изменения, если', 'Apply all changes if')}
            context="predicate"
            mode="expression"
            value={inputText(m.expect)}
            onChange={(v) => setKey('expect', v || undefined)}
          />
          {!!(m.expect || m.conflict) && (
            <Target
              options={destinations}
              label={t('Если условие не выполнено', 'If the condition is false')}
              empty="failure"
              value={inputText(m.conflict)}
              onChange={(v) => setKey('conflict', v || undefined)}
            />
          )}
          <Target
            options={destinations}
            label={t('Если изменение не удалось', 'If a change fails')}
            empty="failure"
            value={inputText(m.invalid)}
            onChange={(v) => setKey('invalid', v || undefined)}
          />
        </More>
      )}
      {error && (
        <p className={css.error} role="alert">
          {error}
        </p>
      )}
      <div className={css.tail}>
        <button className={css.secondary} onClick={onCancel}>
          {t('Отмена', 'Cancel')}
        </button>
        <button className={css.primary} disabled={uploading} onClick={submit}>
          {blocks.some((b) => b.id === block.id)
            ? t('Применить', 'Apply')
            : t('Добавить блок', 'Add block')}
        </button>
      </div>
    </div>
  )
}
