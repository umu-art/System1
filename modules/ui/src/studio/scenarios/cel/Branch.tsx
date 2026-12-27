import { useState, type ReactNode } from 'react'
import { ChevronRight, ListFilter, Plus, SquareFunction } from 'lucide-react'
import { useLocale } from '@/studio/locale'
import type { GraphData, Meta } from '../lifecycle'
import { ExpressionField } from './index'
import { useVariables } from './VariablePicker'
import { Comparison } from './Comparison'
import type { Variable } from './variables'
import {
  formulaText,
  blankRule,
  canCheckPresence,
  readRules,
  writeFormula,
  writeRules,
  type Rules,
} from './condition'
import css from '../Editor.module.css'
import s from './Branch.module.css'

export { conditionProblem } from './condition'

function Examples({ variables }: { variables: Variable[] }) {
  const { t } = useLocale()
  const text =
    variables.find((item) => item.kind === 'string' && !item.optional)?.path ?? 'event.text'
  const list = variables.find((item) => item.kind === 'list')?.path
  const optional = variables.find((item) => item.optional && canCheckPresence(item.path))?.path
  const examples = [
    [
      t(
        'После удаления пробелов осталось от 1 до 80 символов',
        'Between 1 and 80 characters after trimming',
      ),
      `${text}.trim() != "" && size(${text}.trim()) <= 80`,
    ],
    [
      t('Ответ входит в список', 'Reply is in a list'),
      `${text} in ${t('["Да", "да"]', '["Yes", "yes"]')}`,
    ],
    [t('В тексте есть цифра', 'Text contains a digit'), `${text}.matches("[0-9]")`],
  ]
  if (list)
    examples.push([
      t('В списке есть непустой элемент', 'List contains a non-null item'),
      `${list}.exists(x, x != null)`,
    ])
  if (optional)
    examples.push([
      t('Поле присутствует в объекте', 'Field is present on the object'),
      'has(' + optional + ')',
    ])
  return (
    <details className={s.examples}>
      <summary>
        <ChevronRight size={14} />
        {t('Примеры формул', 'Formula examples')}
      </summary>
      {examples.map(([name, formula]) => (
        <div key={formula}>
          {name}
          <code>{formula}</code>
        </div>
      ))}
    </details>
  )
}

type Props = {
  blocks: GraphData
  blockId: string
  value?: Meta
  change: (value: Meta) => void
  index: number
  count: number
  controls: ReactNode
  onAdd: () => void
  children: ReactNode
}

export function Branch(props: Props) {
  const { t } = useLocale()
  const { value, index, count, onAdd, children } = props
  if (!value)
    return (
      <>
        <button type="button" className={css.secondary} onClick={onAdd}>
          <Plus size={15} />
          {t('Добавить ветку', 'Add branch')}
        </button>
        <section className={s.card}>
          <b>{t('Иначе', 'Else')}</b>
          {children}
        </section>
      </>
    )
  return (
    <>
      {!index && count > 1 && (
        <small>{t('Сработает первая подходящая ветка.', 'The first matching branch runs.')}</small>
      )}
      <section className={s.card}>
        <BranchCondition {...props} value={value} />
        <div className={s.destination}>{children}</div>
      </section>
    </>
  )
}

function BranchCondition({
  blocks,
  blockId,
  value,
  change,
  index,
  controls,
  count,
}: Props & { value: Meta }) {
  const { t } = useLocale()
  const variables = useVariables({ blocks, blockId, context: 'predicate' })
  const rules = readRules(value, variables)
  const formula = formulaText(value, rules, variables)
  const [editing, setEditing] = useState<{ text: string; original: Rules | null } | null>(null)
  const advanced = editing?.text === formula || !rules
  const save = (next: Rules) => change(writeRules(value, next, variables))
  const all = t('Выполнены все условия', 'All conditions match')
  const any = t('Выполнено хотя бы одно условие', 'Any condition matches')
  const and = t('И', 'And')
  const or = t('Или', 'Or')
  const multiple = rules && rules.rows.length > 1
  const join = rules?.join === '&&' ? and : or
  return (
    <>
      <div className={s.head}>
        <b>{index ? t('Иначе если', 'Else if') : t('Если', 'If')}</b>
        {rules && (
          <button
            type="button"
            className={s.mode}
            aria-label={
              advanced
                ? t('Вернуться к сравнениям', 'Back to comparisons')
                : t('Ввести формулу', 'Use a formula')
            }
            onClick={() => setEditing(advanced ? null : { text: formula, original: rules })}
          >
            {advanced ? (
              <>
                <ListFilter size={14} />
                {t('Сравнения', 'Comparisons')}
              </>
            ) : (
              <>
                <SquareFunction size={14} />
                {t('Формула', 'Formula')}
              </>
            )}
          </button>
        )}
        {count > 1 && controls}
      </div>
      {advanced ? (
        <>
          <ExpressionField
            blocks={blocks}
            blockId={blockId}
            mode="expression"
            context="predicate"
            label={t('Формула условия', 'Condition formula')}
            value={formula}
            multiline
            onChange={(expr) => {
              const original = editing?.text === formula ? editing.original : rules
              setEditing({ text: expr, original })
              change(writeFormula(value, expr, original, variables))
            }}
          />
          <Examples variables={variables} />
        </>
      ) : (
        <>
          {multiple && (
            <div className={s.logic}>
              <div
                role="group"
                className={s.segmented}
                aria-label={t('Как связать условия', 'How to combine conditions')}
              >
                {(['&&', '||'] as const).map((key) => (
                  <button
                    key={key}
                    type="button"
                    aria-pressed={rules.join === key}
                    onClick={() => save({ ...rules, join: key })}
                  >
                    {key === '&&' ? and : or}
                  </button>
                ))}
              </div>
              <small>{rules.join === '&&' ? all : any}</small>
            </div>
          )}
          {rules.rows.map((rule, i) => (
            <div key={i} className={s.row}>
              {i > 0 && <div className={s.join}>{join}</div>}
              <Comparison
                rule={rule}
                variables={variables}
                onChange={(r) => save({ ...rules, rows: rules.rows.with(i, r) })}
                onRemove={
                  multiple
                    ? () => save({ ...rules, rows: rules.rows.filter((_, j) => i !== j) })
                    : undefined
                }
              />
            </div>
          ))}
          {rules.rows.every((r) => r.ref) && (
            <div className={s.add}>
              {(multiple ? [rules.join] : (['&&', '||'] as const)).map((key) => (
                <button
                  key={key}
                  type="button"
                  className={css.secondary}
                  title={key === '&&' ? all : any}
                  onClick={() => save({ join: key, rows: [...rules.rows, blankRule()] })}
                >
                  <Plus size={13} />
                  {multiple ? t('Ещё условие', 'Add condition') : key === '&&' ? and : or}
                </button>
              ))}
            </div>
          )}
          {rules.rows.some((r) => r.ref === 'event.text') && (
            <small>
              {t(
                'У файла без подписи нет текста. Используйте сохранённый ответ.',
                'A file without a caption has no text. Use the saved reply.',
              )}
            </small>
          )}
        </>
      )}
    </>
  )
}
