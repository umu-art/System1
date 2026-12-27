import { Check } from 'lucide-react'
import { useLocale } from '@/studio/locale'
import { BlockIcon } from '../BlockIcon'
import type { Variable } from './variables'
import menu from './VariableMenu.module.css'
import s from './ExpressionField.module.css'

export function useVariableOptions(variables: Variable[], query: string, results = false) {
  const { t } = useLocale()
  const kinds = {
    string: t('Текст', 'Text'),
    number: t('Число', 'Number'),
    bool: t('Да / нет', 'Yes / no'),
    object: t('Объект', 'Object'),
    list: t('Список', 'List'),
    any: '',
  }
  const needle = query.toLowerCase().trim()
  const grouped =
    !needle && variables.some((item) => item.sourceId) && variables.some((item) => !item.sourceId)
  const groups = new Map<string, Variable[]>()
  const visible = variables.filter((item) => !grouped || !!item.sourceId === results)
  const rank = (item: Variable) =>
    item.sourceId
      ? 6
      : item.path === 'event.text'
        ? 5
        : item.path.startsWith('dialog')
          ? 4
          : item.path.startsWith('state')
            ? 3
            : item.path.startsWith('input')
              ? 2
              : 1
  for (const item of visible.sort(
    (a, b) => rank(a) - rank(b) || Number(a.optional) - Number(b.optional),
  )) {
    const { path, label, kind, group } = item
    const words = [group, path, item.rawReference, label, kinds[kind]].join(' ').toLowerCase()
    if (!needle.split(/\s+/).every((word) => words.includes(word))) continue
    if (!groups.has(group)) groups.set(group, [])
    groups.get(group)!.push(item)
  }
  return { grouped, groups, kinds, options: [...groups.values()].flat() }
}

export function VariableOptions({
  entries: { groups, kinds },
  selected,
  active,
  optionId,
  setIndex,
  onPick,
  advanced,
  writing,
}: {
  entries: ReturnType<typeof useVariableOptions>
  selected?: string
  active: number
  optionId: (index: number) => string
  setIndex: (index: number) => void
  onPick: (variable: Variable) => void
  advanced?: boolean
  writing?: boolean
}) {
  const { t } = useLocale()
  let position = 0
  return (
    <>
      {[...groups].map(([group, items]) => (
        <div key={group} role="group" aria-label={group}>
          <div className={s.group + ' ' + menu.heading}>
            {items[0].sourceKind && <BlockIcon kind={items[0].sourceKind} size={21} />}
            <span>{group}</span>
          </div>
          {items.map((item) => {
            const i = position++
            return (
              <button
                id={optionId(i)}
                key={item.path}
                className={s.option + ' ' + menu.item}
                type="button"
                role="option"
                aria-selected={i === active}
                tabIndex={-1}
                onMouseDown={(event) => event.preventDefault()}
                onPointerMove={() => setIndex(i)}
                onClick={() => onPick(item)}
              >
                <span>{item.label}</span>
                {item.path === selected && <Check size={14} aria-hidden />}
                {item.kind !== 'any' && <small>{kinds[item.kind]}</small>}
                {!writing && item.optional && (
                  <small>{t('Не всегда есть', 'May be missing')}</small>
                )}
                {advanced && <code>{item.path}</code>}
              </button>
            )
          })}
        </div>
      ))}
    </>
  )
}
