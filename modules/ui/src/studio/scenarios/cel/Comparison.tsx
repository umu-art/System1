import { useState } from 'react'
import { ChevronDown, X, Check } from 'lucide-react'
import { useLocale } from '@/studio/locale'
import { Select } from '@/studio/Select'
import { Picker, VariableSelect } from './VariablePicker'
import { isLength, isRef, presence, type Rule, type Op } from './condition'
import {
  comparisonFields,
  initialValue,
  selectOperator,
  selectSource,
  type ValueKind,
} from './conditionFields'
import type { Variable } from './variables'
import css from '../Editor.module.css'
import s from './Branch.module.css'

function Operand({
  label,
  value,
  variables,
  onPick,
}: {
  label: string
  value: string
  variables: Variable[]
  onPick: (variable: Variable) => void
}) {
  const { t } = useLocale()
  const found = variables.find((item) => item.rawReference === value)
  const name = found?.label ?? (value || t('Выберите переменную', 'Choose a variable'))
  return (
    <Picker variables={variables} selected={found?.path} label={label} onPick={onPick}>
      <button
        type="button"
        className={s.operand}
        aria-label={label + ' · ' + name}
        title={found && [found.label, found.group].join(' · ')}
      >
        <span>{name}</span>
        {found && <small>{found.group}</small>}
        <ChevronDown size={15} aria-hidden />
      </button>
    </Picker>
  )
}

export function Comparison({
  rule,
  variables,
  onChange,
  onRemove,
  fixedSource = false,
}: {
  rule: Rule
  variables: Variable[]
  onChange: (next: Rule) => void
  onRemove?: () => void
  fixedSource?: boolean
}) {
  const { t } = useLocale()
  const { ref, op, value } = rule
  const { kind, target, ops, types, type } = comparisonFields(rule, variables)
  const size =
    kind === 'list'
      ? t('Число элементов', 'Item count')
      : kind === 'object'
        ? t('Число полей', 'Field count')
        : t('Длина', 'Length')
  const container = kind === 'list' || kind === 'object'
  const labels: Record<Op, string> = {
    eq: t('Равно', 'Equals'),
    ne: t('Не равно', 'Does not equal'),
    gt: t('Больше', 'Greater than'),
    ge: t('Не меньше', 'At least'),
    lt: t('Меньше', 'Less than'),
    le: t('Не больше', 'At most'),
    contains: t('Содержит', 'Contains'),
    startsWith: t('Начинается с', 'Starts with'),
    endsWith: t('Заканчивается на', 'Ends with'),
    present: t('Переменная задана', 'Variable exists'),
    absent: t('Переменная отсутствует', 'Variable is missing'),
    'length.eq': isLength(op)
      ? size + t(container ? ' равно' : ' равна', ' equals')
      : container
        ? size
        : t('Длина текста', 'Text length'),
    'length.ne': size + t(container ? ' не равно' : ' не равна', ' does not equal'),
    'length.gt': size + t(' больше', ' greater than'),
    'length.ge': size + t(' не меньше', ' at least'),
    'length.lt': size + t(' меньше', ' less than'),
    'length.le': size + t(' не больше', ' at most'),
  }
  const names: Record<ValueKind, string> = {
    string: t('Текст', 'Text'),
    number: t('Число', 'Number'),
    bool: t('Да / нет', 'Yes / no'),
    ref: t('Переменная', 'Variable'),
    null: t('Пустое значение', 'Empty value'),
  }
  const left = t('Что сравнить', 'What to compare')
  const right = t('С чем сравнить', 'Compare against')
  const source = variables.find((v) => v.rawReference === ref)
  // A legacy path may be absent from the picker. Keep its manual input
  // mounted while replacing it, even when the author clears the field.
  const [editingPath, setEditingPath] = useState(false)
  const refs = variables.filter((v) => v.rawReference)
  const other = refs
    .filter((v) => !fixedSource || v.rawReference !== ref)
    .filter(
      (v) =>
        target === 'any' ||
        v.kind === target ||
        v.kind === 'any' ||
        (isRef(value) && v.rawReference === value.ref),
    )
  return (
    <div className={css.field}>
      {!fixedSource && (
        <div className={s.line}>
          {(ref && !source) || editingPath ? (
            <VariableSelect
              label={left}
              value={ref}
              variables={refs}
              reference
              onChange={(path) => {
                const next = refs.find((v) => v.rawReference === path)
                setEditingPath(!next)
                onChange(next ? selectSource(rule, next, variables) : { ...rule, ref: path })
              }}
            />
          ) : (
            <Operand
              label={left}
              value={ref}
              variables={refs}
              onPick={(item) => onChange(selectSource(rule, item, variables))}
            />
          )}
          {onRemove && (
            <button
              type="button"
              className={css.icon}
              aria-label={t('Удалить сравнение', 'Remove comparison')}
              onClick={onRemove}
            >
              <X size={15} />
            </button>
          )}
        </div>
      )}
      {ref && !source && (
        <small>
          {t(
            'Переменной нет в списке доступных на этом шаге.',
            'This variable is not listed for this step.',
          )}
        </small>
      )}
      {ref && (
        <>
          <div className={s.comparison}>
            <Select
              aria-label={t('Сравнение', 'Comparison')}
              className={s.operator}
              value={op}
              onValueChange={(key) => onChange(selectOperator(rule, key as Op, variables))}
            >
              {ops.map((key) => (
                <option key={key} value={key}>
                  {labels[key]}
                </option>
              ))}
            </Select>
            {!presence(op) && (
              <Select
                aria-label={t('Тип значения', 'Value type')}
                value={type}
                className={s.type}
                onValueChange={(key) =>
                  onChange({ ...rule, value: initialValue(key as ValueKind) })
                }
              >
                {types.map((key) => (
                  <option key={key} value={key}>
                    {names[key]}
                  </option>
                ))}
              </Select>
            )}
          </div>
          {!presence(op) &&
            (isRef(value) ? (
              <Operand
                label={right}
                value={value.ref}
                variables={other}
                onPick={(item) => onChange({ ...rule, value: { ref: item.rawReference! } })}
              />
            ) : typeof value === 'boolean' ? (
              <div className={s.segmented} role="group" aria-label={right}>
                {[true, false].map((v) => (
                  <button
                    type="button"
                    key={String(v)}
                    aria-pressed={value === v}
                    onClick={() => onChange({ ...rule, value: v })}
                  >
                    {value === v && <Check size={14} />}
                    {v ? t('Да', 'Yes') : t('Нет', 'No')}
                  </button>
                ))}
              </div>
            ) : typeof value === 'number' ? (
              <input
                aria-label={right}
                type="number"
                placeholder={t('Введите число', 'Enter a number')}
                min={isLength(op) ? 0 : undefined}
                step={isLength(op) ? 1 : 'any'}
                value={Number.isFinite(value) ? value : ''}
                onChange={(e) => onChange({ ...rule, value: e.currentTarget.valueAsNumber })}
              />
            ) : typeof value === 'string' ? (
              <input
                aria-label={right}
                value={value}
                autoComplete="off"
                placeholder={t('Введите текст', 'Enter text')}
                onChange={(e) => onChange({ ...rule, value: e.currentTarget.value })}
              />
            ) : null)}
          {source?.optional && !presence(op) && (
            <small>{t('Значение есть не всегда.', 'This value may be missing.')}</small>
          )}
        </>
      )}
    </div>
  )
}
