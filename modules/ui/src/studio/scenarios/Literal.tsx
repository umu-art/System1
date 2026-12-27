import { Select as StudioSelect } from '@/studio/Select'
import { useState } from 'react'
import { useLocale } from '../locale'
import { ExpressionField } from './cel'
import { VariableSelect, useVariables } from './cel/VariablePicker'
import { readJSON } from './blocks/shared'
import type { GraphData, Meta } from './lifecycle'
import css from './Editor.module.css'

type Props = {
  blocks: GraphData
  blockId: string
  label: string
  value: unknown
  onChange: (value: unknown) => void
  assignmentIndex?: number
  context?: 'value' | 'listItem'
  mode?: 'scalar' | 'number' | 'text' | 'ref' | 'comparison' | 'count' | 'assignment' | 'delta'
}
export const writable =
  /^(?:input|state|dialog)\.[A-Za-z][A-Za-z0-9_]*(?:\.(?:[A-Za-z][A-Za-z0-9_]*|[0-9]+))*$/
export const readable =
  /^(?:event\.text|(?:input|state|dialog)\.[A-Za-z][A-Za-z0-9_]*(?:\.(?:[A-Za-z][A-Za-z0-9_]*|[0-9]+))*|.+\.result(?:\.(?:[A-Za-z][A-Za-z0-9_]*|[0-9]+))*)$/

export function Literal({
  blocks,
  blockId,
  value,
  label,
  mode = 'scalar',
  onChange,
  assignmentIndex,
  context,
}: Props) {
  const { t } = useLocale()
  const assignment = mode === 'assignment' || mode === 'delta'
  const data = assignment && typeof value === 'string' ? readJSON(value) : value
  // set.assign strings are formulas. Only JSON strings can be edited as plain text.
  const [writingFormula, setWritingFormula] = useState(false)
  const kind =
    value === null
      ? 'null'
      : typeof value === 'object'
        ? 'ref'
        : mode === 'assignment' && !writingFormula && value === ''
          ? 'string'
          : assignment && typeof value === 'string' && (writingFormula || typeof data !== 'string')
            ? 'formula'
            : typeof value
  const options: Record<string, string> = {
    string: t('Текст', 'Text'),
    number: t('Число', 'Number'),
    boolean: t('Да / нет', 'Yes / no'),
    null: t('Нет значения', 'No value'),
    ref: t('Переменная', 'Variable'),
    formula: t('Переменная или формула', 'Variable or formula'),
  }
  const variable = kind === 'ref' ? String((value as Meta).ref ?? '') : ''
  const kinds = {
    number: ['number', 'ref'],
    ref: ['ref'],
    text: ['string', 'ref'],
    count: ['number'],
    comparison: ['string', 'number', 'boolean', 'null'],
    scalar: ['string', 'number', 'boolean', 'null', 'ref'],
    assignment: ['string', 'number', 'boolean', 'null', 'formula'],
    delta: ['number', 'formula'],
  }[mode]
  if (!kinds.includes(kind)) kinds.push(kind)
  const compact = assignment && ['string', 'number', 'boolean'].includes(kind)
  return (
    <div className={compact ? css.field + ' ' + css.inlineValue : css.field}>
      {kinds.length > 1 && (
        <label className={css.field}>
          {label}
          <StudioSelect
            value={kind}
            onChange={(e) => {
              const defaults: Record<string, unknown> = {
                number: 0,
                boolean: false,
                null: null,
                string: assignment ? '""' : '',
                ref: { ref: '' },
                formula: '',
              }
              setWritingFormula(e.target.value === 'formula')
              onChange(defaults[e.target.value])
            }}
          >
            {kinds.map((name) => (
              <option value={name} key={name}>
                {options[name]}
              </option>
            ))}
          </StudioSelect>
        </label>
      )}
      {kind === 'string' && (
        <input
          aria-label={label}
          autoComplete="off"
          value={String(data ?? '')}
          onChange={(e) => onChange(assignment ? JSON.stringify(e.target.value) : e.target.value)}
        />
      )}
      {kind === 'number' && kinds.length === 1 && <span>{label}</span>}
      {kind === 'number' && (
        <input
          aria-label={label}
          type="number"
          step="any"
          value={Number.isNaN(value) ? '' : String(value)}
          onChange={(e) => onChange(e.currentTarget.valueAsNumber)}
        />
      )}
      {kind === 'boolean' && (
        <StudioSelect
          aria-label={label}
          value={String(value)}
          onChange={(e) => onChange(e.target.value === 'true')}
        >
          <option value="true">{t('Да', 'Yes')}</option>
          <option value="false">{t('Нет', 'No')}</option>
        </StudioSelect>
      )}
      {kind === 'formula' && (
        <ExpressionField
          blocks={blocks}
          blockId={blockId}
          assignmentIndex={assignmentIndex}
          context={context}
          multiline={context === 'listItem'}
          label={t('Источник значения', 'Value source')}
          mode="expression"
          value={String(value)}
          onChange={(v) => {
            setWritingFormula(true)
            onChange(v)
          }}
        />
      )}
      {kind === 'ref' && (
        <>
          {kinds.length === 1 && <span>{label}</span>}
          <Reference
            blocks={blocks}
            blockId={blockId}
            label={label}
            value={variable}
            onChange={(ref) => onChange({ ref })}
          />
          {variable === 'event.text' && (
            <small>
              {t(
                'У файла без подписи нет текста. Используйте сохранённый ответ.',
                'A file without a caption has no text. Use the saved reply.',
              )}
            </small>
          )}
        </>
      )}
    </div>
  )
}

function Reference({
  blocks,
  blockId,
  label,
  value,
  onChange,
}: Pick<Props, 'blocks' | 'blockId' | 'label'> & {
  value: string
  onChange: (ref: string) => void
}) {
  const variables = useVariables({ blocks, blockId })
  return (
    <VariableSelect
      variables={variables}
      label={label}
      value={value}
      onChange={onChange}
      reference
    />
  )
}
