import type { WorkflowBlockDto } from 's1-ui-api'
import { inspectExpressions } from '../cel/inspect.ts'
import { readGraph } from '../workflow.ts'
import {
  canonical,
  inRange,
  object,
  optional,
  readJSON,
  saveAsPath,
  string,
  targetId,
  translate,
  writePath,
  type Fields,
  type Locale,
  type Target,
  type Translate,
} from './shared.ts'
import { decodeWeb, emptyWeb, webError, webMetadata, type WebDraft } from './web.ts'

export type Rule = {
  id: string
  type: 'empty' | 'min' | 'max' | 'contains' | 'expression'
  argument: string
  source?: string
  message: string
  version?: 1 | 2
}
export type QuestionDraft = {
  fileIds?: unknown
  kind: 'question'
  id: string
  text: string
  variable: string
  rules: Rule[]
  legacy?: {
    waitId: string
    checkId: string
    version?: 1 | 2
    priority?: number
    scope?: 'run'
    resetAfterReceive?: true
  }
  next: Target
}
export type Option = {
  command: string
  text: string
  value: string
  target: Target
  // This button emits a command but has no branch in the current run.
  external?: true
  // Transient only. A detour through another workflow in the picker mustn't
  // replace a custom local command when the author restores that branch.
  localCommand?: string
  customCommand?: true
}
export type ChoiceDraft = {
  fileIds?: unknown
  kind: 'choice'
  id: string
  waitId: string
  routeId: string
  text: string
  version?: 1 | 2
  // A command wait only accepts the one local button. Never replace it
  // with a free-text wait when editing a label or reordering the menu.
  waitForCommand?: true
  // While editing, remember the exact wait if a second local branch is undone.
  restoreCommandWait?: true
  // An explicit follow-up to a message is separate from the destination of a saved reply.
  afterSend?: string
  waitScope?: 'run'
  omitReset?: true
  priority?: number
  capture?: string
  mode: 'save' | 'branch'
  finishConfirmed?: boolean
  customValues: boolean
  variable: string
  options: Option[]
  next: string
}
export type CheckoutDraft = {
  fileIds?: unknown
  kind: 'checkout'
  id: string
  messageId: string
  waitId: string
  amount: string
  description: string
  text: string
  version?: 2
  button: string
  paid: Target
  canceled: Target
  error: Target
}
export type LargeDraft = QuestionDraft | ChoiceDraft | CheckoutDraft | WebDraft
export type LargeKind = LargeDraft['kind']
export type Output = { source: string; path: (string | number)[]; label: string; target: string }
export type LargeBlock = {
  id: string
  ids: string[]
  kind: LargeKind
  draft: LargeDraft
  hint: string
  outputs: Output[]
  entries?: { id: string; label: string }[]
  next?: Pick<Output, 'source' | 'path'> & { endOfQuestion?: string }
}

const unique = () => crypto.randomUUID().replaceAll('-', '').slice(0, 20)
export const newOption = (): Option => ({
  command: '/pick_' + unique(),
  text: '',
  value: '',
  target: '',
})
// Remembered picker state is useful if the author switches actions again,
// but it isn't an edit when the original button has been restored.
export function draftContent(draft: LargeDraft) {
  if (draft.kind !== 'choice') return canonical(draft)
  return canonical({
    ...draft,
    restoreCommandWait: undefined,
    options: draft.options.map((option) => ({
      ...option,
      localCommand: undefined,
      customCommand: undefined,
    })),
  })
}

export function messageOnly(draft: ChoiceDraft) {
  return draft.options.every((option) => option.external)
}

export function withChoiceOptions(draft: ChoiceDraft, options: Option[]): ChoiceDraft {
  if (!draft.waitForCommand && !draft.restoreCommandWait) return { ...draft, options }
  // A single command wait cannot dispatch two different button presses.
  const exact = options.filter((o) => !o.external).length === 1
  return {
    ...draft,
    options,
    waitForCommand: exact || undefined,
    restoreCommandWait: !exact || undefined,
  }
}

export function chooseWorkflow(option: Option, command: string, custom = false): Option {
  return {
    ...option,
    localCommand: option.external ? option.localCommand : option.command,
    customCommand: custom || undefined,
    target: '',
    external: true,
    command,
  }
}

export function chooseBranch(option: Option, target: Target): Option {
  if (!option.external) return { ...option, target }
  const { external: _external, customCommand: _custom, localCommand, ...button } = option
  return { ...button, command: localCommand ?? newOption().command, target }
}

export const newRule = (id: string): Rule => ({
  id: id + '__retry_' + unique(),
  type: 'empty',
  argument: '',
  message: '',
  version: 2,
})
export const newMessage = (): Target => ({ id: 'message_' + unique(), text: '' })

export function emptyLargeBlock(kind: LargeKind, id: string, next = ''): LargeDraft {
  switch (kind) {
    case 'web':
      return emptyWeb(id, next)
    case 'choice':
      return {
        kind,
        id,
        text: '',
        version: 2,
        waitId: id + '__wait',
        routeId: id + '__check',
        mode: 'save',
        customValues: false,
        variable: 'input.',
        options: [newOption(), newOption()],
        next,
      }
    case 'question':
      return { kind, id, text: '', variable: '', rules: [], next }
    case 'checkout':
      return {
        kind,
        id,
        messageId: id + '__link',
        waitId: id + '__wait',
        amount: '',
        description: '',
        text: '',
        version: 2,
        button: '',
        paid: next,
        canceled: '',
        error: '',
      }
  }
}

export function rubles(amount: string) {
  const match = /^(0|[1-9]\d{0,9})(?:[,.](\d{1,2}))?$/.exec(amount.trim())
  if (!match) return ''
  const value = match[1] + '.' + (match[2] || '').padEnd(2, '0')
  return value === '0.00' ? '' : value
}

function rejectsMissingText(source: string) {
  return `!has(${source}) || ${source} == null || ${source}.trim() == ''`
}

export function ruleExpression(rule: Rule) {
  switch (rule.type) {
    case 'empty':
      return rule.source ? rejectsMissingText(rule.source) : 'event.text.trim() == ""'
    case 'min':
      return 'size(' + (rule.source ?? 'event.text') + ') < ' + Number(rule.argument)
    case 'max':
      return 'size(' + (rule.source ?? 'event.text') + ') > ' + Number(rule.argument)
    case 'contains':
      return 'event.text.contains(' + JSON.stringify(rule.argument) + ')'
    case 'expression':
      return rule.argument
  }
}

function choiceExpression(d: ChoiceDraft) {
  const values = Object.fromEntries(
    d.options.map((o) => [o.command, d.customValues ? o.value : o.text]),
  )
  return JSON.stringify(values) + '[event.text]'
}

function block(id: string, type: string, metadata: Fields): WorkflowBlockDto {
  return { id, type, metadata: JSON.stringify(metadata) }
}

// A dedicated save after validation has an optional next of its own.
export function needsQuestionEnd(d: QuestionDraft) {
  return !d.variable || !!d.legacy
}

// Both wait_message.next and condition.default require an actual target.
// Without a value to write, terminate with a supported set whose only action
// is skipped before any variable access. No message, write or extra wait.
// Match the exact shape below, never the id suffix alone.
export function questionEnd(id: string) {
  return block(id + '__end', 'set', {
    assign: [{ var: 'state.studioEnd', op: 'unset', when: 'false' }],
  })
}

export function buildLargeBlock(d: LargeDraft, locale: Locale = 'ru') {
  const t = translate(locale)
  const { id } = d
  const group: WorkflowBlockDto[] = []
  const extra: WorkflowBlockDto[] = []
  const outputs: Output[] = []
  let next: LargeBlock['next']
  const add = (source: string, path: Output['path'], label: string, value: Target) => {
    const target = targetId(value)
    if (target) outputs.push({ source, path, label, target })
    else if (path[0] === 'next' || path[0] === 'default' || path[1] === 'success')
      next = { source, path }
    if (typeof value === 'object')
      extra.push(block(target, 'send_message', { text: value.text, syntaxVersion: 2 }))
  }

  switch (d.kind) {
    case 'question': {
      const wait = d.legacy?.waitId ?? id + '__wait'
      const check = d.legacy?.checkId ?? id + '__check'
      const save = id + '__save'
      // A reply is always available on the wait. Only add a separate write if requested.
      const write = !needsQuestionEnd(d)
      const terminal = !write && !d.next ? questionEnd(id) : undefined
      const after = write ? save : (terminal?.id ?? targetId(d.next))
      group.push(
        block(id, 'send_message', {
          text: d.text,
          ...(d.fileIds !== undefined ? { fileIds: d.fileIds } : {}),
          syntaxVersion: d.legacy ? d.legacy.version : 2,
          next: wait,
        }),
      )
      group.push(
        block(wait, 'wait_message', {
          resetAfterReceive: d.legacy ? d.legacy.resetAfterReceive : true,
          next: d.rules.length ? check : after,
          ...(d.legacy
            ? {
                ...optional('saveAs', d.variable.slice(6)),
                priority: d.legacy.priority,
                scope: d.legacy.scope,
              }
            : {}),
        }),
      )
      if (d.rules.length) {
        group.push(
          block(check, 'condition', {
            cases: d.rules.map((r) => ({
              expr: ruleExpression(r.source ? { ...r, source: d.variable || undefined } : r),
              next: r.id,
            })),
            default: after,
          }),
        )
        for (const r of d.rules) {
          group.push(
            block(r.id, 'send_message', {
              text: r.message,
              syntaxVersion: d.legacy ? r.version : 2,
              next: wait,
            }),
          )
        }
      }
      if (!write) {
        const source = d.rules.length ? check : wait
        const path = [d.rules.length ? 'default' : 'next']
        if (terminal) {
          group.push(terminal)
          next = { source, path, endOfQuestion: id }
        } else add(source, path, t('Далее', 'Next'), d.next)
        break
      }
      group.push(
        block(save, 'set_value', {
          ref: d.variable,
          value: { ref: wait + '.result.text' },
          ...optional('next', targetId(d.next)),
        }),
      )
      add(save, ['next'], t('Далее', 'Next'), d.next)
      break
    }
    case 'choice': {
      const local = d.options.filter((o) => !o.external)
      const buttons = d.options.map(({ text, command }) => ({ text, command }))
      group.push(
        block(id, 'send_message', {
          text: d.text,
          ...(d.fileIds !== undefined ? { fileIds: d.fileIds } : {}),
          syntaxVersion: d.version,
          ...(buttons.length ? { buttons } : {}),
          ...optional('next', local.length ? d.waitId : (d.afterSend ?? '')),
        }),
      )
      // A button destination must never become an unconditional next step.
      if (!local.length) {
        add(id, ['next'], t('Далее', 'Next'), d.afterSend ?? '')
        break
      }
      if (d.waitForCommand) {
        const button = local[0]
        group.push(
          block(d.waitId, 'command', {
            command: button?.command ?? '',
            scope: 'run',
            next: button ? targetId(button.target) : '',
          }),
        )
        if (button) add(d.waitId, ['next'], button.text, button.target)
        break
      }
      group.push(
        block(d.waitId, 'wait_message', {
          resetAfterReceive: d.omitReset ? undefined : true,
          scope: d.waitScope,
          priority: d.priority,
          saveAs: d.capture,
          next: d.routeId,
        }),
      )
      if (d.mode === 'save') {
        const save = id + '__save'
        const allowed = JSON.stringify(d.options.map((o) => o.command))
        group.push(
          block(d.routeId, 'condition', {
            cases: [{ expr: 'event.text in ' + allowed, next: save }],
            default: id,
          }),
        )
        group.push(
          block(save, 'set', {
            assign: [{ var: d.variable, op: 'set', value: choiceExpression(d) }],
            ...optional('next', d.next),
          }),
        )
        add(save, ['next'], t('Далее', 'Next'), d.next)
      } else {
        const ref = d.capture ? 'input.' + d.capture : d.waitId + '.result.text'
        group.push(
          block(d.routeId, 'condition', {
            cases: local.map((o) => ({
              predicate: 'eq',
              ref,
              value: o.command,
              next: targetId(o.target),
            })),
            default: id,
          }),
        )
        local.forEach((o, i) => add(d.routeId, ['cases', i, 'next'], o.text, o.target))
      }
      break
    }
    case 'checkout': {
      group.push(
        block(id, 'create_invoice', {
          amount: { currency: 'RUB', value: rubles(d.amount) },
          ...optional('description', d.description),
          next: d.messageId,
          ...optional('onError', targetId(d.error)),
        }),
      )
      group.push(
        block(d.messageId, 'send_message', {
          text: d.text,
          ...(d.fileIds !== undefined ? { fileIds: d.fileIds } : {}),
          syntaxVersion: d.version,
          buttons: [{ text: d.button, url: { ref: id + '.result.paymentUrl' } }],
          next: d.waitId,
        }),
      )
      group.push(
        block(d.waitId, 'wait_payment', {
          paymentId: { ref: id + '.result.paymentId' },
          onSucceeded: targetId(d.paid),
          onCanceled: targetId(d.canceled),
        }),
      )
      add(d.waitId, ['onSucceeded'], t('Оплачено', 'Paid'), d.paid)
      add(d.waitId, ['onCanceled'], t('Оплата не прошла', 'Payment unsuccessful'), d.canceled)
      add(id, ['onError'], t('Ошибка создания счёта', 'Invoice error'), d.error)
      break
    }
    case 'web': {
      const { http, poll } = webMetadata(d)
      group.push(block(id, 'http', http))
      if (d.poll.enabled) group.push(block(d.poll.id, 'poll_http', poll))
      add(d.poll.enabled ? d.poll.id : id, ['on', 'success'], t('Успешно', 'Success'), d.success)
      add(id, ['on', 'error'], t('Ошибка запроса', 'Request failed'), d.error)
      add(id, ['on', 'timeout'], t('Тайм-аут запроса', 'Request timed out'), d.timeout)
      if (d.poll.enabled) {
        add(d.poll.id, ['on', 'error'], t('Ошибка проверки', 'Status check failed'), d.poll.error)
        add(
          d.poll.id,
          ['on', 'timeout'],
          t('Время ожидания истекло', 'Deadline reached'),
          d.poll.timeout,
        )
      }
    }
  }
  return { replacement: group.concat(extra), ids: group.map((b) => b.id), outputs, next }
}

const commandName = /^\/[a-z0-9_]{1,32}$/
const missing = (target: Target) => (typeof target === 'string' ? !target : !target.text.trim())

function draftError(d: LargeDraft, t: Translate): string {
  if (d.kind === 'web') return webError(d, t)
  if (!d.text.trim()) return t('Напишите сообщение клиенту', 'Write a message to the customer')
  if (
    ((d.kind === 'question' && !!d.variable) ||
      (d.kind === 'choice' && d.mode === 'save' && !messageOnly(d))) &&
    !writePath.test(d.variable)
  )
    return t(
      'Имя переменной начинается с латинской буквы. Допустимы цифры, _ и вложенные поля через точку.',
      'Start a variable name with a letter. Use letters A–Z, numbers, underscores and dots for nested fields.',
    )
  if (d.kind === 'question') {
    if (typeof d.next !== 'string' && missing(d.next))
      return t('Напишите сообщение после ответа.', 'Enter a message after the reply.')
    if (d.legacy && d.variable && !saveAsPath.test(d.variable))
      return t(
        'Для ответа нужно одно имя до 64 символов без точек.',
        'Use a single name up to 64 characters without dots.',
      )
    for (let i = 0; i < d.rules.length; i++) {
      const r = d.rules[i]
      const title = t('Проверка ', 'Rule ') + (i + 1) + ' · '
      if (!r.message.trim())
        return title + t('Напишите, что исправить в ответе', 'Explain how to correct the reply')
      if (r.type !== 'empty' && !r.argument.trim())
        return title + t('Заполните условие', 'Enter a condition')
      if (
        (r.type === 'min' || r.type === 'max') &&
        !inRange(r.argument, 1, Number.MAX_SAFE_INTEGER)
      )
        return title + t('Укажите положительное целое число', 'Enter a positive integer')
      if ([...ruleExpression(r)].length > 8192)
        return title + t('Условие длиннее 8192 символов', 'The condition exceeds 8192 characters')
    }
    const min = Math.max(
      0,
      ...d.rules.filter((r) => r.type === 'min').map((r) => Number(r.argument)),
    )
    if (d.rules.some((r) => r.type === 'max' && Number(r.argument) < min))
      return t('Минимальная длина больше максимальной', 'The minimum length exceeds the maximum')
  } else if (d.kind === 'choice') {
    if (d.options.some((o) => !o.text.trim()))
      return t('Дайте название каждой кнопке', 'Label each button')
    if (new Set(d.options.map((o) => o.text.trim())).size !== d.options.length)
      return t('Укажите разные названия кнопок', 'Give each button a different label')
    if (
      d.options.some((o) => !commandName.test(o.command)) ||
      new Set(d.options.map((o) => o.command)).size !== d.options.length
    )
      return t(
        'У кнопок должны быть разные команды вида /option',
        'Each button needs a distinct command like /option',
      )
    const local = d.options.filter((o) => !o.external)
    if (d.mode === 'save' && (d.waitForCommand || local.length !== d.options.length))
      return t(
        'Сохранить можно только выбор в текущем сценарии.',
        'Only local choices can be saved.',
      )
    if (d.waitForCommand && local.length !== 1)
      return t(
        'Выберите одну кнопку для продолжения этого сценария.',
        'Choose one button to continue this workflow.',
      )
    if (d.options.some((o) => o.external && o.target))
      return t('Укажите одно действие для кнопки.', 'Choose one action per button.')
    if (!local.length) return ''
    if (d.mode === 'branch' && local.some((o) => missing(o.target)))
      return t(
        'Для каждой кнопки выберите шаг или напишите ответ',
        'Choose a step or write a reply for each button',
      )
    if (d.mode === 'save') {
      if (d.options.some((o) => o.target) && !d.next && !d.finishConfirmed)
        return t(
          'Выберите общий следующий шаг или подтвердите завершение после записи.',
          'Choose the shared next step or confirm that the workflow ends here.',
        )
      if (d.customValues && d.options.some((o) => !o.value.trim()))
        return t('Укажите значение для каждой кнопки', 'Set a value for each button')
      if ([...choiceExpression(d)].length > 8192)
        return t(
          'Сократите значения. Выражение для записи длиннее 8192 символов.',
          'Shorten the values. The assignment exceeds 8192 characters.',
        )
    }
  } else {
    if (!rubles(d.amount))
      return t(
        'Укажите сумму от 0,01 до 9 999 999 999,99 ₽',
        'Enter a RUB amount between 0.01 and 9,999,999,999.99',
      )
    if (d.description && (!d.description.trim() || [...d.description].length > 128))
      return t(
        'Описание платежа должно содержать от 1 до 128 символов',
        'Payment descriptions must contain 1–128 characters',
      )
    if (!d.button.trim()) return t('Подпишите кнопку оплаты', 'Enter a payment button label')
    if (missing(d.paid) || missing(d.canceled) || (typeof d.error === 'object' && missing(d.error)))
      return t(
        'Выберите шаг или напишите сообщение для каждого исхода оплаты',
        'Choose a step or write a message for each payment outcome',
      )
  }
  return ''
}

type Index = Map<string, Fields>

function freeStepId(base: string, types: ReadonlyMap<string, string>) {
  let candidate = base
  for (let i = 2; types.has(candidate); i++) candidate = base + '_' + i
  return candidate
}

function syntaxVersion(value: unknown) {
  return value === 1 || value === 2 ? value : undefined
}

function decodeRule(entry: unknown, index: Index, saved?: string): Rule {
  const branch = object(entry)
  const id = string(branch.next)
  const message = string(index.get(id)?.text)
  const expr = string(branch.expr)
  if (saved && expr === rejectsMissingText(saved))
    return { id, message, type: 'empty', argument: '', source: saved }
  const captured = /^size\((input\.[A-Za-z][A-Za-z0-9_]*)\) ([<>]) (\d+)$/.exec(expr)
  if (captured && captured[1] === saved)
    return {
      id,
      message,
      type: captured[2] === '<' ? 'min' : 'max',
      argument: captured[3],
      source: saved,
    }
  const length = /^size\(event\.text\) ([<>]) (\d+)$/.exec(expr)
  const contains = /^event\.text\.contains\((.*)\)$/.exec(expr)
  if (expr === 'event.text.trim() == ""') return { id, message, type: 'empty', argument: '' }
  if (length) return { id, message, type: length[1] === '<' ? 'min' : 'max', argument: length[2] }
  if (contains && typeof readJSON(contains[1]) === 'string')
    return { id, message, type: 'contains', argument: string(readJSON(contains[1])) }
  return { id, message, type: 'expression', argument: expr }
}

function decode(
  block: WorkflowBlockDto,
  index: Index,
  types: Map<string, string>,
): LargeDraft | null {
  const id = block.id
  const m = index.get(id)
  if (!m) return null
  const following = string(m.next)
  const second = index.get(following)
  if (block.type === 'http') return decodeWeb(id, m)
  // A terminal menu still has editable actions after its last local button
  // disappears. Never treat an unknown or shared wait as a terminal menu.
  const exact = types.get(following) === 'command' && second?.scope === 'run'
  if (
    block.type === 'send_message' &&
    Array.isArray(m.buttons) &&
    m.buttons.length &&
    (m.next === undefined || exact)
  ) {
    const options = m.buttons.map((raw): Option => {
      const button = object(raw)
      const command = string(button.command)
      const local = exact && command === second.command
      return {
        text: string(button.text),
        command,
        target: local ? string(second.next) : '',
        value: '',
        ...(!local && { external: true as const }),
      }
    })
    return {
      kind: 'choice',
      id,
      waitId: exact ? following : freeStepId(id + '__wait', types),
      routeId: freeStepId(id + '__check', types),
      waitForCommand: exact || undefined,
      text: string(m.text),
      ...(m.fileIds !== undefined ? { fileIds: m.fileIds } : {}),
      version: syntaxVersion(m.syntaxVersion),
      mode: 'branch',
      options,
      variable: 'input.',
      customValues: false,
      next: '',
    }
  }
  if (!second) return null
  const thirdId = string(second.next)
  const third = index.get(thirdId)
  if (block.type === 'create_invoice' && third && Array.isArray(second.buttons)) {
    return {
      kind: 'checkout',
      id,
      messageId: following,
      waitId: thirdId,
      amount: string(object(m.amount).value),
      description: string(m.description),
      error: string(m.onError),
      text: string(second.text),
      ...(second.fileIds !== undefined ? { fileIds: second.fileIds } : {}),
      version: second.syntaxVersion === 2 ? 2 : undefined,
      button: string(object(second.buttons[0]).text),
      paid: string(third.onSucceeded),
      canceled: string(third.onCanceled),
    }
  }
  if (block.type !== 'send_message') return null
  if (types.get(following) !== 'wait_message') return null
  if (Array.isArray(m.buttons) && third && Array.isArray(third.cases)) {
    const branches = third.cases
    const save = index.get(id + '__save')
    const saving = object(branches[0]).next === id + '__save' && Array.isArray(save?.assign)
    const row = saving ? object((save!.assign as unknown[])[0]) : {}
    const values = saving
      ? object(readJSON(string(row.value).slice(0, -'[event.text]'.length)))
      : {}
    // Only local buttons have cases. Rebuilding the group below must reproduce
    // all predicates and their original order, including the fallback.
    const targets = new Map(branches.map((b) => [object(b).value, string(object(b).next)]))
    const options = m.buttons.map((b): Option => {
      const button = object(b)
      const command = string(button.command)
      return {
        command,
        text: string(button.text),
        value: string(values[command]),
        target: saving ? '' : (targets.get(command) ?? ''),
        ...(!saving && !targets.has(command) && { external: true as const }),
      }
    })
    return {
      kind: 'choice',
      id,
      waitId: following,
      routeId: thirdId,
      waitScope: second.scope === 'run' ? 'run' : undefined,
      omitReset: second.resetAfterReceive === undefined ? true : undefined,
      text: string(m.text),
      ...(m.fileIds !== undefined ? { fileIds: m.fileIds } : {}),
      version: syntaxVersion(m.syntaxVersion),
      priority:
        typeof second.priority === 'number' &&
        Number.isInteger(second.priority) &&
        second.priority >= 0
          ? second.priority
          : undefined,
      capture:
        typeof second.saveAs === 'string' && /^[A-Za-z][A-Za-z0-9_]{0,63}$/.test(second.saveAs)
          ? second.saveAs
          : undefined,
      mode: saving ? 'save' : 'branch',
      options,
      variable: saving ? string(row.var) : 'input.',
      customValues: saving && options.some((o) => o.value !== o.text),
      next: saving ? string(save?.next) : '',
    }
  }
  // A persistent listener or an independent entry cannot be reduced to one reply.
  if (second.scope === 'entry' || second.resetAfterReceive === false) return null
  function continuation(target: string) {
    if (target !== id + '__end' || types.get(target) !== 'set') return target
    return canonical(index.get(target)) === canonical(readJSON(questionEnd(id).metadata))
      ? ''
      : target
  }
  // An ordinary business condition after the reply must stay on the canvas.
  const branches = types.get(thirdId) === 'condition' ? third?.cases : undefined
  const retries =
    Array.isArray(branches) &&
    branches.every((c) => {
      const branch = object(c)
      const retry = string(branch.next)
      return (
        typeof branch.expr === 'string' &&
        types.get(retry) === 'send_message' &&
        index.get(retry)?.next === following
      )
    })
      ? branches
      : []
  const after = retries.length ? string(third?.default) : thirdId
  const save =
    after === id + '__save' && types.get(after) === 'set_value' ? index.get(after) : undefined
  const studioWait = following === id + '__wait' && second.saveAs === undefined
  const standard =
    m.syntaxVersion === 2 &&
    second.resetAfterReceive === true &&
    second.scope === undefined &&
    second.priority === undefined &&
    (!retries.length || thirdId === id + '__check')
  // Keep Studio's separate assignment attached to its question. Otherwise
  // preserve the original wait, including any direct write before validation.
  if (!studioWait || (!standard && !save)) {
    const variable = typeof second.saveAs === 'string' ? 'input.' + second.saveAs : ''
    const checkId = retries.length ? thirdId : freeStepId(id + '__check', types)
    return {
      kind: 'question',
      id,
      text: string(m.text),
      ...(m.fileIds !== undefined ? { fileIds: m.fileIds } : {}),
      variable,
      next: continuation(after),
      legacy: {
        waitId: following,
        checkId,
        version: syntaxVersion(m.syntaxVersion),
        resetAfterReceive: second.resetAfterReceive === true ? true : undefined,
        priority:
          typeof second.priority === 'number' &&
          Number.isInteger(second.priority) &&
          second.priority >= 0
            ? second.priority
            : undefined,
        scope: second.scope === 'run' ? 'run' : undefined,
      },
      rules: retries.map((c) => {
        const rule = decodeRule(c, index, variable || undefined)
        return { ...rule, version: syntaxVersion(index.get(rule.id)?.syntaxVersion) }
      }),
    }
  }
  return {
    kind: 'question',
    id,
    text: string(m.text),
    ...(m.fileIds !== undefined ? { fileIds: m.fileIds } : {}),
    variable: save ? string(save.ref) : '',
    next: save ? string(save.next) : continuation(after),
    rules: retries.map((c) => decodeRule(c, index)),
  }
}

function summary(d: LargeDraft, locale: Locale) {
  switch (d.kind) {
    case 'question':
      return d.text
    case 'choice':
      return d.text
    case 'checkout':
      return new Intl.NumberFormat(locale, {
        style: 'currency',
        currency: 'RUB',
        minimumFractionDigits: 0,
      }).format(Number(d.amount))
    case 'web':
      return d.request.method + ' ' + new URL(d.request.url).host
  }
}

function collides(d: LargeDraft, commands: Set<string>) {
  return (
    d.kind === 'choice' &&
    !d.waitForCommand &&
    d.options.some((o) => !o.external && commands.has(o.command))
  )
}

export function largeBlocks(
  blocks: WorkflowBlockDto[],
  locale: Locale = 'ru',
): Map<string, LargeBlock> {
  const groups = new Map<string, LargeBlock>()
  const graph = readGraph(blocks, locale)
  if (!graph) return groups
  const index: Index = new Map()
  const types = new Map<string, string>()
  const sources = new Map<string, Set<string>>()
  const claimed = new Set<string>()
  for (const b of blocks) {
    types.set(b.id, b.type)
    const m = readJSON(b.metadata)
    if (m === object(m)) index.set(b.id, object(m))
    for (const route of graph.get(b.id)!.routes) {
      if (!sources.has(route.target)) sources.set(route.target, new Set())
      sources.get(route.target)!.add(b.id)
    }
  }
  // Prefer the first prompt reachable from an entry over its later edit prompt.
  // The metadata array order is not a routing order.
  const order = new Set([...graph.values()].filter((step) => step.entry).map((step) => step.id))
  for (const id of order)
    for (const o of graph.get(id)?.routes ?? []) if (graph.has(o.target)) order.add(o.target)
  for (const b of blocks) order.add(b.id)
  const byId = new Map(blocks.map((b) => [b.id, b]))
  const t = translate(locale)
  const claim = (d: LargeDraft) => {
    if (draftError(d, t)) return false
    const { ids, outputs, replacement, next } = buildLargeBlock(d, locale)
    const members = new Set(ids)
    if (members.size !== ids.length || ids.some((id) => claimed.has(id))) return false
    if (outputs.some((o) => members.has(o.target))) return false
    if (
      replacement.some(
        (b) =>
          graph.get(b.id)?.invalid ||
          types.get(b.id) !== b.type ||
          canonical(index.get(b.id)) !== canonical(readJSON(b.metadata)),
      )
    )
      return false
    let entries: LargeBlock['entries']
    const external = (id: string) =>
      [...(sources.get(id) ?? [])].filter((source) => !members.has(source))
    const secondary = ids.slice(1).filter((id) => external(id).length > 0)
    if (secondary.length) {
      if (d.kind !== 'question' || secondary.length !== 1 || secondary[0] !== ids[1]) return false
      const wait = secondary[0]
      entries = [
        { id: d.id, label: t('Задать вопрос', 'Ask the question') },
        {
          id: wait,
          label: t('Ждать ответа без повтора вопроса', 'Wait for a reply without asking again'),
        },
      ]
    }
    groups.set(d.id, {
      id: d.id,
      kind: d.kind,
      draft: d,
      ids,
      outputs,
      entries,
      next,
      hint: summary(d, locale),
    })
    ids.forEach((id) => claimed.add(id))
    return true
  }
  for (const id of order) {
    if (claimed.has(id)) continue
    const d = decode(byId.get(id)!, index, types)
    if (!d) continue
    // The actual success edge, not an ID suffix, identifies a possible status check.
    // A shared poll, another incoming outcome or unknown metadata keeps it separate.
    if (d.kind === 'web' && types.get(d.success) === 'poll_http') {
      const poll = index.get(d.success)
      if (poll && claim(decodeWeb(id, index.get(id)!, poll))) continue
    }
    claim(d)
  }
  return groups
}

// Validate the submitted projection, not intermediate keystrokes. CEL type checks
// and service-wide constraints are still owned by the workflow validator.
export function largeBlockError(
  d: LargeDraft,
  blocks: WorkflowBlockDto[],
  removeIds: string[] = [],
  locale: Locale = 'ru',
): string {
  const t = translate(locale)
  const problem = draftError(d, t)
  if (problem) return problem
  const removing = new Set(removeIds)
  const keep = blocks.filter((b) => !removing.has(b.id))
  const { ids, replacement, outputs } = buildLargeBlock(d, locale)
  const all = [...keep, ...replacement]
  const graph = readGraph(all, locale)
  if (!graph) return t('В сценарии повторяются идентификаторы шагов', 'Step IDs must be unique')
  if (outputs.some((o) => !graph.has(o.target) || ids.includes(o.target)))
    return t(
      'Выберите существующий шаг за пределами блока',
      'Choose an existing step outside this block',
    )
  if (
    collides(
      d,
      new Set(
        keep
          .filter((b) => b.type === 'command')
          .map((b) => string(object(readJSON(b.metadata)).command)),
      ),
    )
  )
    return t(
      'Команда кнопки уже занята входом в сценарий или ожиданием команды',
      'A button command is already used by a trigger or a command wait',
    )
  const restored = largeBlocks(all, locale).get(d.id)
  const missingSteps = removeIds.filter((id) => !graph.has(id))
  const plainMessage =
    d.kind === 'choice' &&
    messageOnly(d) &&
    replacement.length === 1 &&
    replacement[0].type === 'send_message'
  for (const b of all) {
    if (
      (plainMessage
        ? graph.get(b.id)?.routes.some((r) => missingSteps.includes(r.target))
        : missingSteps.some((id) => b.metadata.includes(id))) ||
      (!ids.includes(b.id) &&
        graph
          .get(b.id)
          ?.routes.some(
            (r) =>
              ids.slice(1).includes(r.target) && !restored?.entries?.some((e) => e.id === r.target),
          ))
    )
      return (
        t('Проверьте ссылку на внутренний шаг из', 'Check the link to an internal step from') +
        ' ' +
        b.id
      )
  }
  for (const b of replacement) {
    if (b.metadata.includes('\\u0000') || readJSON(b.metadata) === undefined)
      return t('Проверьте значения полей', 'Check the field values')
  }
  if (plainMessage && missingSteps.length) {
    // A short wait ID may occur in a label. Only block real references to
    // removed results, including those in branches outside this menu.
    const prior = inspectExpressions(blocks, locale)
    const broken = inspectExpressions(all, locale, blocks).find(
      (issue) =>
        issue.severity === 'error' &&
        !prior.some(
          (old) =>
            old.blockId === issue.blockId &&
            old.field === issue.field &&
            old.message === issue.message,
        ),
    )
    if (broken) return broken.message
  }
  const standalone = plainMessage && !restored && (!d.options.length || !!d.afterSend)
  if (!standalone && restored?.kind !== d.kind)
    return t(
      'Не удалось восстановить блок без потери данных. Проверьте связи между шагами.',
      'Check the routes. This block could not be reopened without losing data.',
    )
  return ''
}
