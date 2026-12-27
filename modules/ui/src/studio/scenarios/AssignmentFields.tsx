import { useState, type ReactNode } from 'react'
import { ChevronRight, FunctionSquare, Plus, X } from 'lucide-react'
import { useLocale } from '@/studio/locale'
import { Select } from '@/studio/Select'
import { VariableDestination } from './blocks/fields'
import { ExpressionField, type ExpressionFieldProps } from './cel'
import { ListMatch, ListReplacement } from './ListMatch'
import { Literal } from './Literal'
import {
  assignmentGroups,
  assignmentLabels,
  type Op,
  changeOperation,
  needsValue,
  type Assignment,
} from './assignment'
import css from './Editor.module.css'
import s from './AssignmentFields.module.css'

type Scope = Pick<ExpressionFieldProps, 'blocks' | 'blockId' | 'assignmentIndex'>

export function More({
  label,
  configured,
  children,
}: {
  label: string
  configured: boolean
  children: ReactNode
}) {
  const [open, setOpen] = useState(configured)
  return (
    <div className={s.more}>
      <button type="button" aria-expanded={open} onClick={() => setOpen(!open)}>
        <ChevronRight size={14} aria-hidden />
        {label}
        {!open && configured && <span className={s.dot} />}
      </button>
      {open && <div className={s.stack}>{children}</div>}
    </div>
  )
}

function Operation({ row, change }: { row: Assignment; change: (row: Assignment) => void }) {
  const { t } = useLocale()
  const labels = assignmentLabels(t)
  function option(op: Op) {
    return (
      <option key={op} value={op}>
        {labels[op]}
      </option>
    )
  }
  return (
    <label className={css.field}>
      {t('Действие', 'Operation')}
      <Select value={String(row.op)} onValueChange={(next) => change(changeOperation(row, next))}>
        {assignmentGroups.basic.map(option)}
        <optgroup label={t('Списки', 'Lists')}>{assignmentGroups.list.map(option)}</optgroup>
        <optgroup label={t('Списки и объекты', 'Lists and objects')}>
          {assignmentGroups.collection.map(option)}
        </optgroup>
      </Select>
    </label>
  )
}

function Bound({
  scope,
  label,
  value,
  onChange,
}: {
  scope: Scope
  label: string
  value: unknown
  onChange: (value: unknown) => void
}) {
  const { t } = useLocale()
  const [editing, setEditing] = useState(typeof value === 'string')
  const formula = editing || typeof value === 'string'
  const toggle = t('Ввести формулу', 'Enter formula') + ' · ' + label
  const clear = t('Убрать границу', 'Remove bound') + ' · ' + label
  if (formula)
    return (
      <div className={s.boundFormula}>
        <ExpressionField
          {...scope}
          label={label}
          mode="expression"
          context="assignment"
          value={String(value ?? '')}
          onChange={(next) => onChange(next || undefined)}
        />
        <button
          className={css.icon}
          type="button"
          aria-label={clear}
          title={clear}
          onClick={() => {
            onChange(undefined)
            setEditing(false)
          }}
        >
          <X size={15} />
        </button>
      </div>
    )
  return (
    <div className={s.bound}>
      <label className={css.field}>
        {label}
        <input
          type="number"
          step="any"
          value={Number.isFinite(value) ? Number(value) : ''}
          onChange={(e) =>
            onChange(e.currentTarget.value === '' ? undefined : e.currentTarget.valueAsNumber)
          }
        />
      </label>
      <button
        className={css.icon}
        type="button"
        aria-label={toggle}
        title={toggle}
        onClick={() => {
          setEditing(true)
          if (value != null) onChange(String(value))
        }}
      >
        <FunctionSquare size={15} />
      </button>
    </div>
  )
}

function ListFields({
  row,
  scope,
  patch,
}: {
  row: Assignment
  scope: Scope
  patch: (fields: Assignment) => void
}) {
  const { t } = useLocale()
  const { op } = row
  const upsert = op === 'upsert_by'
  const remove = op === 'remove_where'
  const extra = row.value !== undefined
  if (upsert)
    return (
      <>
        <label className={css.field}>
          {t('Поле для поиска', 'Field to match')}
          <input
            value={String(row.key ?? '')}
            autoComplete="off"
            spellCheck={false}
            onChange={(e) => patch({ key: e.target.value })}
          />
        </label>
        <p className={css.note}>
          {row.update
            ? t(
                'Если совпадения нет, объект добавится в список. Если есть, сработает формула.',
                'Adds the object if no match is found. Otherwise it applies the formula.',
              )
            : t(
                'Если совпадения нет, объект добавится в список. Если есть, он заменит найденный элемент.',
                'Adds the object if no match is found. Otherwise it replaces the matching item.',
              )}
        </p>
        <More
          label={t('Своя формула при совпадении', 'Custom formula for a match')}
          configured={row.update !== undefined}
        >
          <ExpressionField
            {...scope}
            mode="expression"
            context="listItem"
            label={t('Новое значение элемента', 'New item value')}
            value={String(row.update ?? '')}
            multiline
            onChange={(v) => patch({ update: v || undefined })}
          />
          <p className={css.note}>
            {t(
              'it — найденный элемент, value — новый объект. Формула заменяет элемент целиком.',
              'it is the matching item, value is the new object. The formula replaces the whole item.',
            )}
          </p>
        </More>
      </>
    )
  return (
    <>
      <ListMatch
        scope={scope}
        remove={remove}
        value={String(row.match ?? '')}
        onChange={(match) => patch({ match })}
      />
      {!remove && (
        <ListReplacement
          scope={scope}
          value={String(row.update ?? '')}
          onChange={(update) => patch({ update })}
        />
      )}
      {extra ? (
        <div className={s.extra}>
          <Literal
            {...scope}
            mode="assignment"
            label={t('Значение для формул (value)', 'Value for formulas (value)')}
            value={row.value}
            onChange={(value) => patch({ value })}
          />
          <button
            type="button"
            className={css.icon}
            onClick={() => patch({ value: undefined })}
            aria-label={t('Убрать значение для формул', 'Remove formula value')}
          >
            <X size={15} />
          </button>
        </div>
      ) : (
        <button type="button" className={s.addValue} onClick={() => patch({ value: '' })}>
          <Plus size={14} />
          {t('Значение для формул', 'Value for formulas')}
        </button>
      )}
    </>
  )
}

export function AssignmentFields({
  row,
  scope,
  change,
}: {
  row: Assignment
  scope: Scope
  change: (row: Assignment) => void
}) {
  const { t } = useLocale()
  const op = String(row.op)
  const numeric = op === 'increment' || op === 'decrement'
  const append = op === 'append' || op === 'prepend'
  const object = op === 'merge' || op === 'upsert_by'
  const items = op === 'remove_where' || op === 'update_where' || op === 'upsert_by'
  const patch = (fields: Assignment) => change({ ...row, ...fields })
  return (
    <>
      <VariableDestination
        {...scope}
        value={String(row.var ?? '')}
        onChange={(v) => patch({ var: v })}
      />
      <Operation row={row} change={change} />
      {object ? (
        <ExpressionField
          {...scope}
          mode="expression"
          label={
            op === 'merge'
              ? t('Объект для объединения', 'Object to merge')
              : t('Новый объект', 'New object')
          }
          value={String(row.value ?? '')}
          onChange={(value) => patch({ value })}
          multiline
        />
      ) : (
        needsValue(op) && (
          <Literal
            {...scope}
            label={
              numeric
                ? t('На сколько', 'Amount')
                : append
                  ? t('Новый элемент', 'New item')
                  : t('Значение', 'Value')
            }
            mode={numeric ? 'delta' : 'assignment'}
            value={row.value}
            onChange={(value) => patch({ value })}
          />
        )
      )}
      {numeric && (
        <More
          label={t('Границы результата', 'Result limits')}
          configured={row.min !== undefined || row.max !== undefined}
        >
          <div className={s.bounds}>
            <Bound
              scope={scope}
              label={t('Минимум', 'Minimum')}
              value={row.min}
              onChange={(min) => patch({ min })}
            />
            <Bound
              scope={scope}
              label={t('Максимум', 'Maximum')}
              value={row.max}
              onChange={(max) => patch({ max })}
            />
          </div>
          <p className={css.note}>
            {t(
              'Если результат выйдет за границы, ни одно изменение в этом блоке не применится.',
              'If the result is outside the limits, none of the changes in this block will apply.',
            )}
          </p>
        </More>
      )}
      {append && (
        <More
          label={t('Ограничить длину списка', 'Limit list length')}
          configured={row.max_items !== undefined}
        >
          <label className={css.field}>
            {t('Сколько элементов оставить', 'Items to keep')}
            <input
              type="number"
              min={1}
              step={1}
              placeholder={t('Без ограничения', 'No limit')}
              value={Number.isFinite(row.max_items) ? Number(row.max_items) : ''}
              onChange={(e) =>
                patch({
                  max_items:
                    e.currentTarget.value === '' ? undefined : e.currentTarget.valueAsNumber,
                })
              }
            />
          </label>
          <p className={css.note}>
            {op === 'append'
              ? t(
                  'Лишние элементы удалятся из начала списка.',
                  'Extra items are removed from the beginning of the list.',
                )
              : t(
                  'Лишние элементы удалятся с конца списка.',
                  'Extra items are removed from the end of the list.',
                )}
          </p>
        </More>
      )}
      {items && <ListFields {...{ row, scope, patch }} />}
      <More
        label={t('Условие для этого изменения', 'Condition for this change')}
        configured={!!row.when}
      >
        <ExpressionField
          {...scope}
          label={t('Только если', 'Only if')}
          mode="expression"
          context="predicate"
          value={String(row.when ?? '')}
          onChange={(when) => patch({ when: when || undefined })}
        />
      </More>
    </>
  )
}
