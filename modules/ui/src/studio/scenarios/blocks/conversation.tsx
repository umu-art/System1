import { useRef, useState, type ReactNode } from 'react'
import { ChevronRight } from 'lucide-react'
import { useLocale } from '@/studio/locale'
import {
  Add,
  Controls,
  Destination,
  Expression,
  Field,
  Select,
  Toggle,
  Variable,
  swap,
} from './fields'
import {
  chooseBranch,
  chooseWorkflow,
  messageOnly,
  withChoiceOptions,
  newOption,
  newRule,
  ruleExpression,
  type CheckoutDraft,
  type ChoiceDraft,
  type Option,
  type QuestionDraft,
  type Rule,
} from './model'
import s from './Blocks.module.css'

type Edit<T> = { attachments?: ReactNode; value: T; change: (draft: T) => void }

function MessageText({
  version,
  blockId,
  ...props
}: {
  version?: 1 | 2
  blockId: string
  label: string
  value: string
  onChange: (text: string) => void
}) {
  return version === 1 ? (
    <Field {...props} multiline />
  ) : (
    <Expression {...props} blockId={blockId} mode="template" multiline />
  )
}

function Check({
  rule,
  blockId,
  update,
}: {
  rule: Rule
  blockId: string
  update: (changes: Partial<Rule>) => void
}) {
  const { t } = useLocale()
  return (
    <>
      <Select
        label={t('Ошибка, если', 'Reject if')}
        value={rule.type}
        onChange={(kind) => {
          update({
            type: kind as Rule['type'],
            argument: kind === 'expression' ? ruleExpression(rule) : '',
            source: undefined,
          })
        }}
      >
        <option value="empty">{t('В ответе нет текста', 'The reply has no text')}</option>
        <option value="min">{t('Текст короче минимума', 'The text is too short')}</option>
        <option value="max">{t('Текст длиннее максимума', 'The text is too long')}</option>
        <option value="contains">{t('Есть слово или фраза', 'The text contains a phrase')}</option>
        <option value="expression">{t('Своя формула', 'Custom formula')}</option>
      </Select>
      {rule.type === 'expression' && (
        <Expression
          mode="expression"
          context="predicate"
          blockId={blockId}
          label={t('Условие ошибки', 'Rejection condition')}
          value={rule.argument}
          onChange={(argument) => update({ argument })}
          multiline
        />
      )}
      {(rule.type === 'min' || rule.type === 'max') && (
        <Field
          label={
            rule.type === 'min'
              ? t('Минимум символов', 'Minimum characters')
              : t('Максимум символов', 'Maximum characters')
          }
          inputMode="numeric"
          value={rule.argument}
          onChange={(argument) => update({ argument })}
        />
      )}
      {rule.type === 'contains' && (
        <Field
          label={t('Фрагмент с учётом регистра', 'Text to match, case sensitive')}
          value={rule.argument}
          onChange={(argument) => update({ argument })}
        />
      )}
      <MessageText
        version={rule.version}
        blockId={rule.id}
        label={t('Что попросить исправить', 'Ask the customer to try again')}
        value={rule.message}
        onChange={(message) => update({ message })}
      />
    </>
  )
}

function RuleLabel({ rule }: { rule: Rule }) {
  const { t } = useLocale()
  const n = rule.argument
  switch (rule.type) {
    case 'empty':
      return t('Пустой ответ', 'Empty reply')
    case 'min':
      return n
        ? t(`Меньше ${n} символов`, `Under ${n} characters`)
        : t('Слишком короткий ответ', 'Reply too short')
    case 'max':
      return n
        ? t(`Больше ${n} символов`, `Over ${n} characters`)
        : t('Слишком длинный ответ', 'Reply too long')
    case 'contains':
      return n ? t(`Содержит «${n}»`, `Contains “${n}”`) : t('Содержит фразу', 'Contains a phrase')
    case 'expression':
      return t('Своя формула', 'Custom formula')
  }
}

function RuleCard({ rule, children }: { rule: Rule; children: ReactNode }) {
  const [open, setOpen] = useState(() => !rule.message)
  return (
    <div className={s.rule}>
      <button type="button" onClick={() => setOpen(!open)} aria-expanded={open}>
        <ChevronRight size={15} aria-hidden />
        <span>
          <RuleLabel rule={rule} />
        </span>
      </button>
      {open && <div className={s.stack}>{children}</div>}
    </div>
  )
}

export function Question({
  value: d,
  change,
  attachments,
  requireNext,
}: Edit<QuestionDraft> & { requireNext: boolean }) {
  const { t } = useLocale()
  const rules = (rules: Rule[]) => change({ ...d, rules })
  const previous = useRef(d.variable || 'input.')
  return (
    <>
      <MessageText
        version={d.legacy?.version}
        blockId={d.id}
        label={t('Вопрос клиенту', 'Question for the customer')}
        value={d.text}
        onChange={(text) => change({ ...d, text })}
      />
      {attachments}
      <div className={s.stack}>
        <Toggle
          checked={!!d.variable}
          onChange={(enabled) => {
            if (!enabled) previous.current = d.variable
            change({ ...d, variable: enabled ? previous.current : '' })
          }}
        >
          {t('Сохранить ответ в переменную', 'Save reply to variable')}
        </Toggle>
        {d.variable && (
          <Variable
            label={t('Имя переменной', 'Variable name')}
            value={d.variable}
            blockId={d.id}
            simple={!!d.legacy}
            onChange={(variable) => change({ ...d, variable })}
          />
        )}
      </div>
      <section className={s.section}>
        <h3>{t('Когда переспросить', 'When to ask again')}</h3>
        <p className={s.note}>
          {d.rules.length === 0
            ? t(
                'Сейчас подойдёт любой ответ, даже файл без подписи.',
                'Any reply is accepted, including a file without a caption.',
              )
            : t(
                'Сработает первое подходящее правило. Клиент увидит подсказку и ответит снова.',
                'The customer sees the first matching hint and can reply again.',
              )}
        </p>
        {d.rules.map((rule, i) => {
          const label = t('Правило ', 'Rule ') + (i + 1)
          return (
            <RuleCard key={rule.id} rule={rule}>
              <div className={s.row}>
                <strong>{label}</strong>
                <Controls
                  label={label}
                  up={i ? () => rules(swap(d.rules, i, i - 1)) : undefined}
                  down={i < d.rules.length - 1 ? () => rules(swap(d.rules, i, i + 1)) : undefined}
                  remove={() => rules(d.rules.filter((r) => r !== rule))}
                />
              </div>
              <Check
                rule={rule}
                blockId={d.legacy?.checkId ?? d.id + '__check'}
                update={(changes) => rules(d.rules.with(i, { ...rule, ...changes }))}
              />
            </RuleCard>
          )
        })}
        <Add
          onClick={() => {
            const type = (['empty', 'min', 'max', 'contains'] as const).find(
              (type) => !d.rules.some((r) => r.type === type),
            )
            rules([...d.rules, { ...newRule(d.id), type: type ?? 'expression' }])
          }}
        >
          {t('Добавить правило', 'Add rule')}
        </Add>
      </section>
      <Destination
        label={t('После ответа', 'After a valid reply')}
        required={requireNext}
        value={d.next}
        allowMessage
        onChange={(next) => change({ ...d, next })}
      />
    </>
  )
}

export function Choice({
  value: d,
  change,
  attachments,
  canBranch,
  canChooseWait,
}: Edit<ChoiceDraft> & { canChooseWait: boolean; canBranch: boolean }) {
  const { t } = useLocale()
  const plain = messageOnly(d)
  const saving = !plain && d.mode === 'save'
  const local = d.options.filter((o) => !o.external)
  const external = d.options.length !== local.length
  const direct = d.waitForCommand
  const hadBranches = d.options.some((o) => o.target)
  const options = (options: Option[]) => change(withChoiceOptions(d, options))
  const update = (i: number, patch: Partial<Option>) =>
    options(d.options.with(i, { ...d.options[i], ...patch }))
  return (
    <>
      <MessageText
        version={d.version}
        blockId={d.id}
        label={
          d.options.length
            ? t('Сообщение с кнопками', 'Message with buttons')
            : t('Сообщение', 'Message')
        }
        value={d.text}
        onChange={(text) => change({ ...d, text })}
      />
      {attachments}
      {!plain && !direct && !d.restoreCommandWait && !external && (
        <div className={s.stack}>
          <h3>{t('После выбора', 'After a choice')}</h3>
          <div className={s.segment} role="group" aria-label={t('После выбора', 'After a choice')}>
            <button
              type="button"
              aria-pressed={saving}
              onClick={() => change({ ...d, mode: 'save' })}
            >
              {t('Сохранить ответ', 'Save the choice')}
            </button>
            <button
              type="button"
              aria-pressed={!saving}
              onClick={() =>
                saving &&
                change({
                  ...d,
                  mode: 'branch',
                  finishConfirmed: false,
                  options: d.options.map((o, i) =>
                    !i && !o.target && d.next ? { ...o, target: d.next } : o,
                  ),
                })
              }
            >
              {t('Развести по веткам', 'Branch by button')}
            </button>
          </div>
          <p className={s.note}>
            {saving
              ? t('Один следующий шаг для всех кнопок.', 'All buttons lead to the same next step.')
              : t('У каждой кнопки свой следующий шаг.', 'Choose a next step for each button.')}
          </p>
        </div>
      )}
      {saving && (
        <Variable
          value={d.variable}
          blockId={d.id}
          onChange={(variable) => change({ ...d, variable })}
        />
      )}
      <section className={s.section}>
        <h3>
          {t('Кнопки', 'Buttons')} · {d.options.length}
        </h3>
        {saving && (
          <Toggle
            checked={d.customValues}
            onChange={(customValues) =>
              change({
                ...d,
                customValues,
                options: d.options.map((o) => ({ ...o, value: o.value || o.text })),
              })
            }
          >
            {t('Сохранять своё значение вместо подписи', 'Store a custom value for each label')}
          </Toggle>
        )}
        {saving && d.customValues && (
          <div className={s.columnLabels}>
            <span>{t('Подпись', 'Label')}</span>
            <span>{t('Значение', 'Stored value')}</span>
          </div>
        )}
        {d.options.map((option, i) => {
          const label = t('Кнопка ', 'Button ') + (i + 1)
          return (
            <div className={saving ? s.stack : s.card} key={i}>
              <div className={s.row}>
                <Field
                  label={label}
                  hiddenLabel
                  value={option.text}
                  placeholder={label}
                  onChange={(text) => update(i, { text })}
                />
                {saving && d.customValues && (
                  <Field
                    label={label + ' · ' + t('Значение', 'Value')}
                    hiddenLabel
                    value={option.value}
                    placeholder={t('Значение', 'Value')}
                    onChange={(value) => update(i, { value })}
                  />
                )}
                <Controls
                  label={label}
                  up={i ? () => options(swap(d.options, i, i - 1)) : undefined}
                  down={
                    i < d.options.length - 1 ? () => options(swap(d.options, i, i + 1)) : undefined
                  }
                  remove={() => options(d.options.filter((_, index) => index !== i))}
                />
              </div>
              {!saving && (
                <Destination
                  required
                  allowMessage
                  label={t('Действие кнопки', 'Button action')}
                  value={option.target}
                  scenarios={{
                    command: option.external ? option.command : undefined,
                    custom: option.customCommand,
                    commandsOnly: !!option.external && !canBranch && !d.restoreCommandWait,
                    choose: (command, custom) =>
                      options(d.options.with(i, chooseWorkflow(option, command, custom))),
                  }}
                  onChange={(target) => options(d.options.with(i, chooseBranch(option, target)))}
                />
              )}
            </div>
          )
        })}
        <Add
          onClick={() =>
            options([
              ...d.options,
              direct || (plain && d.mode === 'branch')
                ? { ...newOption(), command: '/', external: true }
                : newOption(),
            ])
          }
        >
          {t('Добавить кнопку', 'Add button')}
        </Add>
        {plain ? (
          <Destination
            label={t('После отправки сообщения', 'After sending the message')}
            value={d.afterSend ?? ''}
            onChange={(value) => change({ ...d, afterSend: value || undefined })}
          />
        ) : (
          <p className={s.note}>
            {direct
              ? t(
                  'Обычное сообщение не повторит меню. Сценарий ждёт команду ',
                  'A free-text reply won’t repeat the menu. This workflow waits for ',
                ) +
                local[0]?.command +
                '.'
              : t(
                  'Если вместо нажатия придёт обычный ответ, бот снова покажет кнопки.',
                  'A free-text reply will show the buttons again.',
                )}
          </p>
        )}
        {!plain && (
          <details className={s.more}>
            <summary>{t('Команды кнопок', 'Button commands')}</summary>
            <div className={s.stack}>
              {canChooseWait && !saving && local.length === 1 && (
                <Toggle
                  checked={!!direct}
                  onChange={(enabled) => change({ ...d, waitForCommand: enabled || undefined })}
                >
                  {t('Ждать только команду ', 'Wait only for ')}
                  {local[0].command}
                </Toggle>
              )}
              {!direct && (
                <p className={s.note}>
                  {t(
                    'Для перехода внутри сценария используйте свободную команду.',
                    'Use an unclaimed command for each local branch.',
                  )}
                </p>
              )}
              {d.capture && (
                <p className={s.note}>
                  {t('Команда кнопки сохраняется в ', 'The button command is saved in ')}
                  <code>input.{d.capture}</code>.
                </p>
              )}
              {d.options.map(
                (option, i) =>
                  !option.external && (
                    <Field
                      key={i}
                      label={option.text || t('Кнопка ', 'Button ') + (i + 1)}
                      value={option.command}
                      onChange={(command) => update(i, { command })}
                    />
                  ),
              )}
            </div>
          </details>
        )}
      </section>
      {saving && hadBranches && (
        <p className={s.note}>
          {t(
            'Прежние переходы с кнопок будут заменены. Шаги в этих ветках останутся на графе.',
            'This replaces all button routes. The steps in those branches stay on the graph.',
          )}
        </p>
      )}
      {saving && !d.finishConfirmed && (
        <Destination
          label={t('Общий следующий шаг', 'Shared next step')}
          value={d.next}
          required={hadBranches}
          onChange={(next) => change({ ...d, next })}
        />
      )}
      {saving && hadBranches && !d.next && (
        <Toggle
          checked={!!d.finishConfirmed}
          onChange={(finishConfirmed) => change({ ...d, finishConfirmed })}
        >
          {t('Завершить сценарий после записи', 'End the workflow after saving')}
        </Toggle>
      )}
    </>
  )
}

export function Checkout({ value: d, change, attachments }: Edit<CheckoutDraft>) {
  const { t } = useLocale()
  return (
    <>
      <Field
        label={t('Сумма, ₽', 'Amount, RUB')}
        inputMode="decimal"
        value={d.amount}
        onChange={(amount) => change({ ...d, amount })}
      />
      <Field
        label={t('Описание платежа в ЮKassa', 'Payment description in YooKassa')}
        value={d.description}
        onChange={(description) => change({ ...d, description })}
        maxLength={128}
        placeholder={t('Необязательно', 'Optional')}
      />
      <section className={s.section}>
        <Expression
          mode="template"
          blockId={d.messageId}
          label={t('Сообщение со счётом', 'Invoice message')}
          value={d.text}
          onChange={(text) => change({ ...d, text })}
          multiline
        />
        {attachments}
        <Field
          label={t('Подпись кнопки оплаты', 'Payment button label')}
          value={d.button}
          onChange={(button) => change({ ...d, button })}
        />
        <p className={s.note}>
          {t(
            'Ссылка на оплату подставляется в кнопку. Если в подписи есть цена, при изменении суммы обновите её вручную.',
            'The button uses the payment URL. If its label includes the price, update it when the amount changes.',
          )}
        </p>
      </section>
      <section className={s.section}>
        <h3>{t('Результат оплаты', 'Payment outcome')}</h3>
        <Destination
          required
          allowMessage
          label={t('Оплачено', 'Paid')}
          value={d.paid}
          onChange={(paid) => change({ ...d, paid })}
        />
        <Destination
          required
          allowMessage
          label={t('Оплата не прошла или истекло время', 'Canceled or expired')}
          value={d.canceled}
          onChange={(canceled) => change({ ...d, canceled })}
        />
        <Destination
          failure
          allowMessage
          label={t('Не удалось создать счёт', 'Could not create the invoice')}
          value={d.error}
          onChange={(error) => change({ ...d, error })}
        />
      </section>
    </>
  )
}
