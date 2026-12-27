import { Attachments } from './attachments'
import { useLayoutEffect, useState, useMemo } from 'react'
import { ChevronRight } from 'lucide-react'
import { useLocale } from '@/studio/locale'
import { changes, comparisonUnits, metadata, rebase, type Draft, type GraphData } from './lifecycle'
import { readGraph } from './workflow'
import { availableVariables } from './cel'
import { messageView } from './cel/display'
import { project } from './projection'
import { BlockIcon } from './BlockIcon'
import { titleOf } from './Primitive'
import css from './Editor.module.css'

const fieldLabels: Record<string, [string, string]> = {
  text: ['текст', 'text'],
  next: ['далее', 'next'],
  on: ['исходы', 'outcomes'],
  onError: ['при ошибке', 'on error'],
  default: ['иначе', 'otherwise'],
  cases: ['условия', 'conditions'],
  buttons: ['кнопки', 'buttons'],
  command: ['команда', 'command'],
  scope: ['вход', 'scope'],
  amount: ['сумма', 'amount'],
  assign: ['значения', 'assignments'],
  priority: ['приоритет', 'priority'],
  saveAs: ['имя ответа', 'reply name'],
  fileIds: ['вложения', 'attachments'],
  media: ['вложения', 'attachments'],
  value: ['значение', 'value'],
  ref: ['переменная', 'variable'],
  url: ['адрес запроса', 'request URL'],
  headers: ['заголовки', 'headers'],
  body: ['тело запроса', 'body'],
  request: ['запрос', 'request'],
  query: ['параметры', 'parameters'],
  onSucceeded: ['при успехе', 'when paid'],
  onCanceled: ['при отмене', 'when canceled'],
}
function Summary({ view, id }: { view: View | null; id: string }) {
  const { t } = useLocale()
  const data = view?.steps
  const step = data?.get(id)
  if (!step) return <small>{t('Шага нет', 'No step')}</small>
  return (
    <div className={css.summary}>
      <b>{step.title}</b>
      {step.details.map((d, i) => (
        <p key={i}>
          {d.name} · {d.value}
        </p>
      ))}
      {step.routes.map((edge, i) => (
        <p key={i}>
          {edge.condition || edge.label} →{' '}
          {data?.has(edge.target) ? titleOf(data.get(edge.target)!) : t('Нет шага', 'Missing step')}
        </p>
      ))}
    </div>
  )
}

type View = NonNullable<ReturnType<typeof project>>

function GroupDetails({ view, id }: { view: View; id: string }) {
  const { t } = useLocale()
  const step = view.steps.get(id)
  const group = view.groups.get(id)
  if (!step || !group) return null
  const d = group.draft
  return (
    <div className={css.summary}>
      <b>{step.title}</b>
      {d.kind !== 'web' && <p>{d.kind === 'checkout' ? d.text : step.hint}</p>}
      {d.kind === 'question' && (
        <>
          <p>
            {d.variable
              ? t('Ответ', 'Reply') + ' → ' + d.variable.replace(/^(input|dialog|state)\./, '')
              : t('Без записи в переменную', 'No variable assigned')}
          </p>
          {d.rules.map((r) => (
            <p key={r.id}>
              {r.type === 'empty'
                ? t('Пустой ответ', 'Empty reply')
                : r.type === 'min'
                  ? t('Короче ', 'Shorter than ') + r.argument
                  : r.type === 'max'
                    ? t('Длиннее ', 'Longer than ') + r.argument
                    : r.type === 'contains'
                      ? t('Содержит ', 'Contains ') + r.argument
                      : t('Формула · ', 'Formula · ') + r.argument}{' '}
              → {r.message}
            </p>
          ))}
        </>
      )}
      {d.kind === 'choice' && d.mode === 'save' && (
        <>
          <p>
            {t('Выбор', 'Selection')} → {d.variable}
          </p>
          {d.options.map((o) => (
            <p key={o.command}>
              {o.text}
              {d.customValues ? ' → ' + o.value : ''}
            </p>
          ))}
        </>
      )}
      {d.kind === 'choice' &&
        d.options
          .filter((o) => o.external)
          .map((o) => (
            <p key={o.command}>
              {o.text} → {o.command}
            </p>
          ))}
      {d.kind === 'checkout' && (
        <p>
          {group.hint} · {d.description} · {d.button}
        </p>
      )}
      {d.kind === 'web' && (
        <>
          <p>{group.hint}</p>
          <p>
            {t('Попытки', 'Attempts')} · {d.retry.attempts}
          </p>
          {d.poll.enabled && (
            <p>
              {t('Условие готовности', 'Ready when')} · {d.poll.successWhen}
            </p>
          )}
        </>
      )}
      {d.kind === 'question' && !d.next && (
        <p>
          {t('После ответа', 'After a valid reply')} → {t('Завершить сценарий', 'End workflow')}
        </p>
      )}
      {step.routes.map((r, i) => (
        <p key={i}>
          {d.kind === 'question' ? t('После ответа', 'After a valid reply') : r.label} →{' '}
          {view.steps.has(r.target)
            ? titleOf(view.steps.get(r.target)!)
            : t('Нет шага', 'Missing step')}
        </p>
      ))}
    </div>
  )
}

function Diff({
  serviceId,
  base,
  blocks,
}: {
  serviceId: string
  base: GraphData | null
  blocks: GraphData
}) {
  const { locale, t } = useLocale()
  const [expanded, setExpanded] = useState<Set<string>>(new Set())
  const list = changes(base, blocks)
  const after = project(blocks, locale),
    before = base && project(base, locale)
  if (!list.length) return <p className={css.note}>{t('Нет отличий', 'No differences')}</p>
  const grouped = new Map<string, typeof list>()
  for (const change of list) {
    const owner = after?.container.get(change.id) ?? before?.container.get(change.id) ?? change.id
    if (!grouped.has(owner)) grouped.set(owner, [])
    grouped.get(owner)!.push(change)
  }
  return (
    <div>
      {[...grouped].map(([id, items]) => {
        const step = after?.steps.get(id) ?? before?.steps.get(id)
        const fields = [...new Set(items.flatMap((c) => c.fields))]
        const modified = before?.raw.has(id) && after?.raw.has(id)
        const change = items.length === 1 ? items[0] : null
        // Do not reprint every retry, variable and outcome for a single copy edit.
        const justText =
          change?.prev?.type === 'send_message' &&
          change.next?.type === 'send_message' &&
          fields.length === 1 &&
          fields[0] === 'text'
        const description = modified
          ? [
              ...new Set(
                fields.map(
                  (f) => fieldLabels[f]?.[locale === 'ru' ? 0 : 1] ?? t('настройки', 'settings'),
                ),
              ),
            ].join(', ')
          : ''
        const message = (block: GraphData[number]) => {
          const text = metadata(block).text
          if (typeof text !== 'string' || !text)
            return <p className={css.summary}>{t('Без текста', 'No text')}</p>
          const snapshot = block === change?.prev ? base : blocks
          if (!text.includes('{{') || !snapshot) return <p className={css.summary}>{text}</p>
          const view = messageView(text, availableVariables(snapshot, block.id, locale), locale)
          return (
            <>
              <p className={css.summary}>{view.text}</p>
              {view.marks.length > 0 && (
                <details className={css.original}>
                  <summary>{t('Показать формулы', 'Show formulas')}</summary>
                  <p>{text}</p>
                </details>
              )}
            </>
          )
        }
        const files = (snapshot: GraphData | null, side: 'prev' | 'next') => {
          if (!serviceId || !snapshot || (grouped.size > 1 && !expanded.has(id))) return null
          return items.map((item) => {
            const block = item[side]
            if (
              block?.type !== 'send_message' ||
              !item.fields.some((k) => k === 'fileIds' || k === 'media')
            )
              return null
            const value = metadata(block)
            if (!value.fileIds && !value.media) return null
            return (
              <Attachments
                key={block.id}
                serviceId={serviceId}
                blocks={snapshot}
                blockId={block.id}
                value={value}
              />
            )
          })
        }
        const groupedBefore = before?.groups.has(id),
          groupedAfter = after?.groups.has(id)
        return (
          <details
            className={css.diff}
            key={id}
            open={grouped.size === 1 ? true : undefined}
            onToggle={(event) => {
              const open = event.currentTarget.open
              if (
                grouped.size === 1 ||
                !serviceId ||
                !fields.some((k) => k === 'fileIds' || k === 'media')
              )
                return
              setExpanded((previous) => {
                const next = new Set(previous)
                if (open) next.add(id)
                else next.delete(id)
                return next
              })
            }}
          >
            <summary>
              <ChevronRight size={14} />
              {step && <BlockIcon kind={step} size={26} />}
              <span>
                <b>{step?.title ?? t('Блок', 'Block')}</b>
                <small className={css.difference}>
                  {modified
                    ? description
                      ? t('Изменения · ', 'Changes · ') + description
                      : t('Изменён блок', 'Block edited')
                    : after?.raw.has(id)
                      ? (base ? t('Новый блок', 'New block') : '') +
                        (step?.hint ? (base ? ' · ' : '') + step.hint : '')
                      : t('Блок удалён', 'Removed block')}
                </small>
              </span>
            </summary>
            <div>
              {before && before.raw.has(id) && (
                <>
                  <small>{t('Было', 'Before')}</small>
                  {justText ? (
                    message(change.prev!)
                  ) : groupedBefore ? (
                    <GroupDetails view={before} id={id} />
                  ) : (
                    <Summary view={before} id={id} />
                  )}
                  {files(base, 'prev')}
                </>
              )}
              {after && after.raw.has(id) && (
                <>
                  <small>{t('Станет', 'After')}</small>
                  {justText ? (
                    message(change.next!)
                  ) : groupedAfter ? (
                    <GroupDetails view={after} id={id} />
                  ) : (
                    <Summary view={after} id={id} />
                  )}
                  {files(blocks, 'next')}
                </>
              )}
            </div>
            {step?.kind === 'request' && (
              <p className={css.note}>
                {t(
                  'Содержимое запроса скрыто. Проверьте его в настройках блока.',
                  'Request contents are hidden. Inspect the block settings.',
                )}
              </p>
            )}
          </details>
        )
      })}
    </div>
  )
}

export function Resolve({
  draft,
  serviceId,
  live,
  missing,
  onResolve,
}: {
  serviceId: string
  draft: Draft
  live: GraphData
  missing: string[]
  onResolve: (newDraft: Draft) => void
}) {
  const { t, locale } = useLocale()
  const units = useMemo(() => comparisonUnits(draft.base ?? [], draft.blocks, live), [draft, live])
  function details(id: string, side: 'base' | 'mine' | 'live') {
    const blocks = side === 'base' ? draft.base : side === 'mine' ? draft.blocks : live
    if (!blocks) return null
    const view = project(blocks, locale)
    const members = units.get(id)?.[side] ?? []
    if (!members.length) return <p>{t('Шаг удалён', 'Step removed')}</p>
    if (view?.groups.has(id) && view.groups.get(id)?.ids.length === members.length)
      return <GroupDetails view={view} id={id} />
    return members.map((b) => <Summary key={b.id} view={view} id={b.id} />)
  }
  const [choices, setChoices] = useState(new Map<string, 'mine' | 'live'>())
  useLayoutEffect(() => setChoices(new Map()), [draft, live])
  if (!draft.base)
    return (
      <p role="alert">
        {t(
          'Этот идентификатор уже занят. Автоматическая замена недоступна.',
          'This ID is already in use. Cannot replace automatically.',
        )}
      </p>
    )
  const merged = rebase(draft.base, draft.blocks, live, choices, units)
  const all = rebase(draft.base, draft.blocks, live, new Map(), units).conflicts
  const combined = readGraph(merged.blocks, locale)
  const broken =
    !merged.conflicts.length && (!combined?.size || [...combined.values()].some((s) => s.invalid))
  return (
    <div className={css.form}>
      <p>
        {t(
          'Сценарий изменился после начала работы. Правки разных шагов можно собрать вместе.',
          'The workflow changed while you were working. Edits to different steps can be combined.',
        )}
      </p>
      {!!missing.length && (
        <p className={css.warning}>
          {t(
            'Часть настроек запросов не сохранилась в браузере. Они будут взяты из текущего сценария.',
            'Some request settings were not saved in this browser. Current settings will be used.',
          )}
        </p>
      )}
      <details>
        <summary>
          {t('Что изменилось в опубликованной версии', 'Changes to the published version')}
        </summary>
        <Diff serviceId={serviceId} base={draft.base} blocks={live} />
      </details>
      {all.map((id) => (
        <div className={css.chunk} key={id}>
          <b>{t('Какой вариант оставить?', 'Which version to keep?')}</b>
          <details>
            <summary>{t('До правок', 'Before either edit')}</summary>
            {details(id, 'base')}
          </details>
          {(['mine', 'live'] as const).map((which) => (
            <div key={which}>
              <label className={css.check}>
                <input
                  type="radio"
                  name={id}
                  checked={choices.get(id) === which}
                  onChange={() => setChoices(new Map(choices).set(id, which))}
                />
                {which === 'mine'
                  ? t('Черновик', 'Draft')
                  : t('Опубликованная версия', 'Published version')}
              </label>
              {details(id, which)}
            </div>
          ))}
        </div>
      ))}
      {!merged.conflicts.length && (
        <>
          <b>{t('Итоговые правки', 'Resulting edits')}</b>
          <Diff serviceId={serviceId} base={live} blocks={merged.blocks} />
        </>
      )}
      {broken && (
        <p role="alert" className={css.error}>
          {t(
            'Вместе эти изменения разрывают связи. Проверьте удалённые шаги.',
            'These changes leave broken links. Check removed steps.',
          )}
        </p>
      )}
      <button
        className={css.primary}
        disabled={!!merged.conflicts.length || broken}
        onClick={() => onResolve({ base: live, blocks: merged.blocks, past: [live], future: [] })}
      >
        {t('Обновить черновик', 'Update draft')}
      </button>
    </div>
  )
}
