import { useState } from 'react'
import { ListFilter, SquareFunction } from 'lucide-react'
import { useLocale } from '@/studio/locale'
import { ExpressionField, type ExpressionFieldProps } from './cel'
import { useVariables } from './cel/VariablePicker'
import { Comparison } from './cel/Comparison'
import {
  blankRule,
  conditionProblem,
  isRef,
  readRules,
  writeRules,
  type Rule,
} from './cel/condition'
import { readJSON } from './blocks/shared'
import { Literal } from './Literal'
import branch from './cel/Branch.module.css'
import css from './Editor.module.css'

type Props = {
  scope: Pick<ExpressionFieldProps, 'blocks' | 'blockId' | 'assignmentIndex'>
  value: string
  onChange: (value: string) => void
}

export function ListMatch({ scope, value, onChange, remove }: Props & { remove: boolean }) {
  const { t, locale } = useLocale()
  // The item is a local CEL binding. Only the comparison editor needs a
  // reference for it. It must never become a writable path in the graph.
  const variables = useVariables({ ...scope, context: 'listPredicate' }).map((v) =>
    v.path === 'it' || v.path === 'value' ? { ...v, rawReference: v.path } : v,
  )
  const rules = readRules({ expr: value }, variables)
  const [draft, setDraft] = useState<Rule>({ ...blankRule(), ref: 'it' })
  const rule = value ? rules?.rows[0] : draft
  const simple =
    rule &&
    rules?.rows.length === 1 &&
    rule.ref === 'it' &&
    !(isRef(rule.value) && rule.value.ref === 'it')
  const [formula, setFormula] = useState(!simple)
  const advanced = formula || !simple
  const label = remove
    ? t('Какие элементы удалить', 'Which items to remove')
    : t('Какие элементы изменить', 'Which items to update')
  function compare(next: Rule) {
    setDraft(next)
    const result = writeRules({}, { join: '&&', rows: [next] }, variables)
    onChange(conditionProblem(result, locale) ? '' : String(result.expr))
  }
  return (
    <>
      <div className={branch.head}>
        <b>{label}</b>
        {simple && (
          <button type="button" className={branch.mode} onClick={() => setFormula(!advanced)}>
            {advanced ? (
              <>
                <ListFilter size={14} />
                {t('Сравнение', 'Comparison')}
              </>
            ) : (
              <>
                <SquareFunction size={14} />
                {t('Формула', 'Formula')}
              </>
            )}
          </button>
        )}
      </div>
      {advanced ? (
        <>
          <ExpressionField
            {...scope}
            mode="expression"
            context="listPredicate"
            label={t('Условие отбора', 'Match condition')}
            value={value}
            onChange={(v) => {
              if (!v) setDraft({ ...blankRule(), ref: 'it' })
              onChange(v)
            }}
          />
          <p className={css.note}>
            {t(
              'it — текущий элемент списка. Условие проверяется для каждого элемента.',
              'it is the current list item. The condition runs for each item.',
            )}
          </p>
        </>
      ) : (
        <Comparison fixedSource variables={variables} rule={rule} onChange={compare} />
      )}
    </>
  )
}

// Unlike an assignment value, update always travels as a string expression.
// Keep the selected scalar type while editing an empty number or a formula.
function replacementInput(source: string) {
  const value = readJSON(source)
  if (value === null || typeof value === 'boolean' || typeof value === 'number') return value
  return source
}

export function ListReplacement({ scope, value, onChange }: Props) {
  const { t } = useLocale()
  const [input, setInput] = useState<unknown>(() => replacementInput(value))
  return (
    <>
      <Literal
        {...scope}
        label={t('Заменить на', 'Replace with')}
        mode="assignment"
        context="listItem"
        value={input}
        onChange={(next) => {
          setInput(next)
          onChange(typeof next === 'number' && !Number.isFinite(next) ? '' : String(next))
        }}
      />
      <p className={css.note}>
        {t(
          'Каждый подходящий элемент заменится целиком.',
          'Each matching item is replaced in full.',
        )}
      </p>
    </>
  )
}
