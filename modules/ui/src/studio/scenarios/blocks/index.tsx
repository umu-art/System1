import { filterTargets } from '../routing'
import { Attachments } from '../attachments'
import { attachmentProblem } from '../attachments/model'
import { destinationLabel, targetItems } from '../DestinationLabel'
import { answerLinks, retarget } from './answer'
import { useMemo, useState } from 'react'
import type { WorkflowBlockDto } from 's1-ui-api'
import { useLocale } from '@/studio/locale'
import { inspectExpressions } from '../cel'
import { redirect, type Port } from '../lifecycle'
import { project } from '../projection'
import { Choice, Checkout, Question } from './conversation'
import { BlockContext } from './fields'
import {
  buildLargeBlock,
  draftContent,
  emptyLargeBlock,
  largeBlockError,
  messageOnly,
  needsQuestionEnd,
  type LargeDraft,
  type LargeKind,
} from './model'
import { WebRequest } from './Request'
import { mentions, updateMentions } from './mentions'
import { canonical } from './shared'
import editor from '../Editor.module.css'
import s from './Blocks.module.css'

export { largeBlocks, type LargeBlock, type LargeKind } from './model'

export type LargeBlockFormProps = {
  kind: LargeKind
  id: string
  blocks: WorkflowBlockDto[]
  userId: string
  serviceId: string
  workflowId: string
  types?: ReadonlySet<string>
  initialNext?: string
  insertion?: Pick<Port, 'source' | 'path' | 'endOfQuestion'>
  onApply: (replacement: WorkflowBlockDto[], removeIds: string[]) => void
  onCancel: () => void
  onDirtyChange?: (dirty: boolean) => void
  resume?: LargeDraft
  checkedMentions?: Set<number>
  capture?: (value: LargeDraft, checkedMentions?: Set<number>) => void
}

export function LargeBlockForm(props: LargeBlockFormProps) {
  const { kind, id, insertion } = props
  return <Editor key={JSON.stringify([id, kind, insertion?.source, insertion?.path])} {...props} />
}

function Editor({
  kind,
  id,
  blocks,
  userId,
  serviceId,
  workflowId,
  initialNext,
  types,
  insertion,
  onApply,
  onCancel,
  onDirtyChange,
  resume,
  checkedMentions,
  capture,
}: LargeBlockFormProps) {
  const { locale, t } = useLocale()
  const view = useMemo(() => project(blocks, locale), [blocks, locale])
  const group = view?.groups.get(id)
  const [uploading, setUploading] = useState(false)
  const [original] = useState(() => group?.draft ?? emptyLargeBlock(kind, id, initialNext))
  const [draft, setDraft] = useState(resume?.kind === kind && resume.id === id ? resume : original)
  const [error, setError] = useState('')
  const [editing] = useState(!!group)
  const stale =
    !view ||
    (editing
      ? !group || group.kind !== kind || canonical(group.draft) !== canonical(original)
      : view.raw.has(id) || (!!insertion && !view.raw.has(insertion.source)))
  const rename =
    group &&
    original.kind === 'question' &&
    draft.kind === 'question' &&
    original.variable &&
    draft.variable !== original.variable
      ? {
          from: original.variable,
          to: draft.variable || { waitId: draft.legacy?.waitId ?? draft.id + '__wait' },
        }
      : null
  const replacement = useMemo(() => {
    const next = buildLargeBlock(draft, locale).replacement
    if (!rename || draft.kind !== 'question' || !draft.legacy) return next
    // On an existing wait + guard the answer is already available in the guard and retry messages.
    return next.map((b) => (b.id === draft.id ? b : retarget(b, rename.from, rename.to)))
  }, [draft, locale, rename?.from, rename?.to])
  const removeIds = group?.ids ?? []
  const [picks, setPicks] = useState(() => new Set(checkedMentions))
  const links = useMemo(
    () =>
      rename
        ? answerLinks(
            blocks.filter((b) => !removeIds.includes(b.id)),
            rename.from,
            rename.to,
          )
        : null,
    [rename?.from, rename?.to, blocks, removeIds],
  )
  const direct = rename && typeof rename.to !== 'string'
  const automatic = direct && !links?.shared
  const follow = links && (automatic || (links.shared ? picks.has(-1) : !picks.has(-1)))
  const linked = follow ? links.changes : []
  const rest = blocks
    .filter((b) => !removeIds.includes(b.id))
    .map((b) => linked.find((x) => x.id === b.id) ?? b)
  const found = useMemo(
    () =>
      original.kind === 'question' && draft.kind === 'question'
        ? mentions(original, draft, [...replacement, ...rest])
        : [],
    [original, draft, replacement, rest],
  )
  const preview = rest.concat(replacement)
  const changedView = follow && linked.length ? project(preview, locale) : null
  const connected =
    !editing && insertion
      ? redirect(preview, { ...insertion, target: initialNext ?? '', label: '' }, id)
      : preview
  const targets = useMemo(() => {
    if (!view) return []
    return targetItems(filterTargets(connected, id, view.targets)).filter(
      ({ step }) => (view.container.get(step.id) ?? step.id) !== id,
    )
  }, [view, id, connected])

  function change(updated: LargeDraft) {
    const nextPicks = new Set<number>()
    if (
      picks.has(-1) &&
      draft.kind === 'question' &&
      updated.kind === 'question' &&
      draft.variable === updated.variable
    )
      nextPicks.add(-1)
    setPicks(nextPicks)
    const dirty = draftContent(updated) !== draftContent(original)
    if (dirty) capture?.(updated, nextPicks)
    setDraft(updated)
    setError('')
    onDirtyChange?.(dirty)
  }

  const requireNext =
    draft.kind === 'question' && needsQuestionEnd(draft) && types?.has('set') === false
  const canBranch = types?.has('wait_message') !== false && types?.has('condition') !== false

  function apply() {
    if (stale) return
    if (draft.kind !== 'web') {
      const problem = attachmentProblem(draft, locale)
      if (problem) return setError(problem)
    }
    if (requireNext && draft.kind === 'question' && !draft.next)
      return setError(t('Выберите блок после ответа.', 'Choose a block after the reply.'))
    const issue = largeBlockError(draft, blocks, removeIds, locale)
    if (issue) return setError(issue)
    const invalid = inspectExpressions(connected, locale).find(
      (i) => i.severity === 'error' && replacement.some((b) => b.id === i.blockId),
    )
    if (invalid) return setError(invalid.message)
    const marked = found.filter((_, i) => picks.has(i))
    const extra = rest.filter((b) => linked.includes(b) || marked.some((m) => m.id === b.id))
    const revised = updateMentions([...replacement, ...extra], marked)
    const updated = connected.map((b) => revised.find((next) => next.id === b.id) ?? b)
    const problem = inspectExpressions(updated, locale).find(
      (i) => i.severity === 'error' && extra.some((m) => m.id === i.blockId),
    )
    if (problem) return setError(problem.message)
    onApply(revised, [...removeIds, ...extra.map((b) => b.id)])
  }

  const attachments = draft.kind !== 'web' && (
    <Attachments
      serviceId={serviceId}
      blocks={connected}
      blockId={draft.kind === 'checkout' ? draft.messageId : draft.id}
      value={draft}
      onChange={(next) => change(next)}
      onBusyChange={setUploading}
    />
  )
  return (
    <BlockContext.Provider
      value={{ blocks: connected, originalBlocks: blocks, targets, userId, serviceId, workflowId }}
    >
      <div className={s.form + ' ' + editor.editForm} data-block-kind={draft.kind}>
        {draft.kind === 'question' && (
          <Question
            requireNext={requireNext}
            attachments={attachments}
            value={draft}
            change={change}
          />
        )}
        {draft.kind === 'choice' && (
          <Choice
            attachments={attachments}
            value={draft}
            change={change}
            canBranch={canBranch}
            canChooseWait={
              canBranch &&
              types?.has('command') !== false &&
              (!editing ||
                (original.kind === 'choice' &&
                  (!!original.waitForCommand || messageOnly(original))))
            }
          />
        )}
        {draft.kind === 'checkout' && (
          <Checkout attachments={attachments} value={draft} change={change} />
        )}
        {draft.kind === 'web' && <WebRequest value={draft} change={change} />}
        {rename && links && !!links.changes.length && (
          <section className={s.section}>
            {automatic ? (
              <h3>
                {t('Эти блоки получат ответ напрямую', 'These blocks will use the reply directly')}
              </h3>
            ) : (
              <>
                <label className={s.toggle}>
                  <input
                    type="checkbox"
                    checked={!!follow}
                    onChange={() => {
                      const next = new Set<number>(picks.has(-1) ? [] : [-1])
                      setPicks(next)
                      capture?.(draft, next)
                    }}
                  />
                  <span>
                    {direct
                      ? t(
                          'Брать ответ из «Вопроса» в других блоках',
                          'Use the question result in other blocks',
                        )
                      : t(
                          'Обновить ссылки на ответ в других блоках',
                          'Update reply references in other blocks',
                        )}{' '}
                    ({links.changes.length})
                  </span>
                </label>
                <p className={s.note}>
                  {links.shared
                    ? t(
                        'Эту переменную могут использовать для других значений. Проверьте, где её заменить.',
                        'The variable can also hold other values. Check where it should change.',
                      )
                    : t(
                        'Настройки вопроса обновятся автоматически.',
                        'The question rules update automatically.',
                      )}
                </p>
              </>
            )}
            {[...new Set(links.changes.map((b) => view?.container.get(b.id) ?? b.id))].map((id) => {
              const item = (changedView ?? view)?.steps.get(id)
              return item ? <div key={id}>{destinationLabel(item, item.title)}</div> : null
            })}
          </section>
        )}
        {!!found.length && (
          <section className={s.section}>
            <h3>{t('Проверить числа в сообщениях', 'Review numbers in messages')}</h3>
            <p className={s.note}>
              {t(
                'Отметьте только те места, где меняется лимит. При новой правке выбор сбросится.',
                'Check only the occurrences that refer to this limit. Another edit resets these choices.',
              )}
            </p>
            {found.map((x, i) => (
              <label className={s.mention} key={i}>
                <input
                  type="checkbox"
                  checked={picks.has(i)}
                  onChange={() => {
                    const next = new Set(picks)
                    if (next.has(i)) next.delete(i)
                    else next.add(i)
                    setPicks(next)
                    capture?.(draft, next)
                  }}
                />
                <span>
                  {x.before}
                  <del>{x.from}</del> <ins>{x.to}</ins>
                  {x.after}
                </span>
              </label>
            ))}
          </section>
        )}
        {(stale || error) && (
          <p className={editor.error} role="alert">
            {stale
              ? t(
                  'Сценарий изменился. Откройте блок заново.',
                  'The workflow changed. Reopen this block.',
                )
              : error}
          </p>
        )}
        <div className={editor.tail}>
          <button type="button" className={editor.secondary} onClick={onCancel}>
            {t('Отмена', 'Cancel')}
          </button>
          <button
            className={editor.primary}
            type="button"
            disabled={stale || uploading}
            onClick={apply}
          >
            {editing ? t('Применить', 'Apply') : t('Добавить блок', 'Add block')}
          </button>
        </div>
      </div>
    </BlockContext.Provider>
  )
}
