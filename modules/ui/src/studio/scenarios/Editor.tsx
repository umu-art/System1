import { useMemo, useRef, useState, useEffect, useLayoutEffect } from 'react'
import { createPortal } from 'react-dom'
import { DropdownMenu } from 'radix-ui'
import {
  ArrowLeft,
  ChevronRight,
  ChevronDown,
  Eye,
  Plus,
  Redo2,
  SquareDashedMousePointer,
  Trash2,
  Undo2,
  X,
} from 'lucide-react'
import { emptyDestination } from './DestinationPicker'
import { destinationLabel } from './DestinationLabel'
import { BlockIcon, type SymbolKind } from './BlockIcon'
import { CopilotButton } from './CopilotButton'
import { canCreate, changedHandoff, unavailableBlock } from './catalog'
import { planRemoval, applyRemoval, removalOptions } from './deletion'
import { useConfirm } from '../Confirm'
import { notify } from '../Notifications'
import type { WorkflowBlockDto as Block } from 's1-ui-api'
import { useLocale } from '@/studio/locale'
import { Graph } from './Graph'
import { ScenarioCommands } from './ScenarioCommandsContext'
import type { ScenarioCommand } from './scenarioCommands'
import { LargeBlockForm } from './blocks'
import type { LargeDraft, LargeKind } from './blocks/model'
import { readJSON } from './blocks/shared'
import {
  history,
  edit,
  same,
  ports,
  replaceBlocks,
  redirect,
  newId,
  type ComponentPorts,
  type Port,
  type Surface,
  type Draft,
  type GraphData,
} from './lifecycle'
import { Primitive, type InputBuffer, Target, initial, titleOf, type BasicKind } from './Primitive'
import { Resolve } from './Resolve'
import { names, project } from './projection'
import css from './Editor.module.css'

type Panel =
  | { type: 'choose'; from?: Port; original: GraphData }
  | { type: 'branch'; original: GraphData; edges: Port[] }
  | {
      type: 'step'
      id: string
      fromDraft?: boolean
      large?: LargeKind
      newBlock?: Block
      from?: Port
      original: GraphData
    }
  | { type: 'delete'; plan: ReturnType<typeof planRemoval>; original: GraphData }
  | { type: 'resolve' }

export type FormBuffer = {
  panel: Extract<Panel, { type: 'step' }>
  large?: LargeDraft
  checkedMentions?: Set<number>
  primitive?: InputBuffer
}
type Props = {
  form?: FormBuffer
  onForm: (value?: FormBuffer) => void
  row: Surface
  scenarioCommands: readonly ScenarioCommand[]
  serviceId: string
  userId: string
  active: boolean
  focus?: { step?: string; add?: boolean }
  status?: 'device' | 'memory' | 'saving'
  missing: string[]
  onWrite: (draft: Draft | null) => void
  onDiscard: () => void
  onPublish: (row: Surface) => Promise<boolean>
  header: HTMLDivElement | null
  busy: boolean
  types?: Set<string>
  componentPorts: ComponentPorts
}
const glyphs: Record<LargeKind | BasicKind, SymbolKind> = {
  send_message: 'message',
  question: 'question',
  choice: 'choice',
  condition: 'condition',
  checkout: 'payment',
  web: 'request',
  set: 'data',
  wait_message: 'wait',
  command: 'wait',
}
function Picker({
  types,
  onSelect,
  from,
  entry,
}: {
  types?: Set<string>
  onSelect: (kind: BasicKind | LargeKind, entry?: boolean) => void
  from?: Port
  entry: boolean
}) {
  const { t } = useLocale()
  const catalog = [
    [
      'send_message',
      t('Сообщение', 'Message'),
      t('Отправить текст, файлы или кнопки', 'Send text, files or buttons'),
    ],
    [
      'question',
      t(...names.question),
      t(
        'Дождаться ответа и при необходимости переспросить',
        'Wait for a reply and ask again if needed',
      ),
    ],
    [
      'choice',
      t(...names.choice),
      t('Предложить варианты на кнопках', 'Let customers choose with buttons'),
    ],
    [
      'condition',
      t('Условие', 'Condition'),
      t('Направить по разным веткам', 'Choose a path based on data'),
    ],
    [
      'checkout',
      t(...names.checkout),
      t('Выставить счёт и дождаться оплаты', 'Send an invoice and wait for payment'),
    ],
    ['web', t(...names.web), t('Получить или отправить данные', 'Get or send data')],
    [
      'set',
      t('Изменить переменные', 'Update variables'),
      t('Записать или вычислить значения', 'Store or compute values'),
    ],
  ] as const
  const supported = (kind: BasicKind | LargeKind) => canCreate(kind, types)
  return (
    <div className={css.catalog}>
      {!from && (
        <>
          <h3>{t('Начало сценария', 'Start workflow')}</h3>
          {supported('command') && (
            <button className={css.item} onClick={() => onSelect('command', true)}>
              <BlockIcon kind="start" size={32} />
              <span>{t('По команде', 'On command')}</span>
              <ChevronRight size={15} />
            </button>
          )}
          {supported('wait_message') && (
            <button className={css.item} onClick={() => onSelect('wait_message', true)}>
              <BlockIcon kind="start" size={32} />
              <span>{t('По входящему сообщению', 'On incoming message')}</span>
              <ChevronRight size={15} />
            </button>
          )}
          {!entry && <h3>{t('Отдельный блок', 'Unconnected block')}</h3>}
        </>
      )}
      {!entry &&
        catalog
          .filter(([kind]) => supported(kind))
          .map(([kind, label, help]) => (
            <button key={kind} className={css.item} onClick={() => onSelect(kind)}>
              <BlockIcon kind={glyphs[kind]} size={34} />
              <span>
                {label}
                <small>{help}</small>
              </span>
              <ChevronRight size={15} />
            </button>
          ))}
    </div>
  )
}

export function Editor({
  row,
  scenarioCommands,
  form,
  onForm,
  userId,
  serviceId,
  active,
  status,
  missing,
  onWrite,
  onDiscard,
  onPublish,
  header,
  busy,
  focus,
  types,
  componentPorts,
}: Props) {
  const { locale, t } = useLocale()
  const [panel, setPanel] = useState<Panel | null>(form?.panel ?? null)
  const [selected, setSelected] = useState(form?.panel.id ?? '')
  const [live, setLive] = useState(false)
  const [dirty, setDirty] = useState(!!form)
  function track(d: boolean) {
    setDirty(d)
    if (!d) onForm()
  }

  const [error, setError] = useState('')
  const [answers, setAnswers] = useState(new Map<string, string>())
  const [multi, setMulti] = useState<Set<string> | null>(null)
  const [ask, confirmation] = useConfirm()
  const visited = useRef<Props['focus']>(undefined)
  const rail = useRef<HTMLElement>(null)

  const draft = row.draft
  const showingLive = live && !!row.live && !!draft && !same(draft.blocks, draft.base)
  // A refetch must not change the base of an open edit. Apply against the
  // exact graph that was opened, then compare with any newer live graph.
  const data =
    panel?.type === 'step' && !showingLive
      ? panel.original
      : (draft?.blocks ?? row.live ?? form?.panel.original ?? [])
  const outdated =
    !showingLive && panel?.type === 'step' && !same(panel.original, draft?.blocks ?? row.live)
  useLayoutEffect(() => {
    if (!showingLive) setLive(false)
  }, [showingLive])
  const shown = showingLive ? row.live! : data
  const graph = useMemo(() => project(shown, locale), [shown, locale])
  const pending = !!draft && !same(draft.blocks, draft.base)
  const stale = !!draft && (!same(draft.base, row.live) || !!missing.length)
  // A clean inspector can be left open in a hidden tab while another
  // tab replaces its draft.
  useLayoutEffect(() => {
    if (outdated && !dirty && (draft || row.live)) reset(null)
  }, [outdated, dirty])
  const leave = t('Закрыть блок без сохранения?', 'Discard unapplied edits to this block?')
  function open(next: Panel | null, after?: () => void) {
    if (busy) return
    const proceed = () => {
      reset(next)
      after?.()
    }
    if (dirty) {
      ask({
        title: leave,
        description: t(
          'Последние изменения в этом блоке будут потеряны.',
          'Text and settings will revert to the last applied edit.',
        ),
        action: t('Закрыть без сохранения', 'Discard edit'),
        proceed,
      })
    } else proceed()
  }
  function reset(next: Panel | null) {
    if (form || dirty) onForm()
    setPanel(next)
    setDirty(false)
    setError('')
    setAnswers(new Map())
    setMulti(null)
    if (rail.current) rail.current.scrollTop = 0
  }
  // Closing a workflow tab or switching services keeps the private form in
  // the owner-scoped cache. Cancel only on explicit discard or replacement.
  useEffect(() => {
    if (!active || !focus || !graph || visited.current === focus || dirty) return
    visited.current = focus
    setLive(false)
    if (!focus.step) {
      reset(null)
      return
    }
    const id = graph.container.get(focus.step) ?? focus.step
    if (!graph.steps.has(id)) return
    setSelected(id)
    if (focus.add && graph.steps.get(id)?.entry && !graph.outgoing.get(id)?.length) {
      const start = data.find((b) => b.id === id)
      const from = start && ports(start, locale, true).find((p) => p.path[0] === 'next')
      if (from) {
        reset({ type: 'choose', original: data, from })
        return
      }
    }
    reset({
      type: 'step',
      fromDraft: !!draft,
      id,
      large: graph.groups.get(id)?.kind,
      original: data,
    })
  }, [active, focus])
  useEffect(() => {
    if (!active || busy || !graph || confirmation || showingLive || dirty || missing.length) return
    function handle(e: KeyboardEvent) {
      if (
        e.defaultPrevented ||
        e.isComposing ||
        e.altKey ||
        document.querySelector(
          'dialog[open], [role=menu], [role=listbox], [role=alertdialog], [role=dialog]',
        ) ||
        (e.target instanceof Element &&
          e.target.closest(
            'textarea,input,select,[contenteditable=true],[role=combobox],[role=textbox]',
          ))
      )
        return
      const mod = e.metaKey || e.ctrlKey
      const z = e.code === 'KeyZ' || e.key.toLowerCase() === 'z'
      const y = e.code === 'KeyY' || e.key.toLowerCase() === 'y'
      if (mod && (z || y)) {
        e.preventDefault()
        travel(y || e.shiftKey)
      } else if (
        !mod &&
        (e.key === 'Delete' || e.key === 'Backspace') &&
        panel?.type !== 'delete' &&
        (multi?.size || (panel?.type === 'step' && !creating))
      ) {
        e.preventDefault()
        remove(multi ?? new Set([stepId]))
      } else if (e.key === 'Escape' && multi) {
        e.preventDefault()
        reset(null)
      } else if (
        mod &&
        (e.key.toLowerCase() === 'a' || e.code === 'KeyA') &&
        (multi || (e.target instanceof Element && e.target.closest('[data-s1-editor]')))
      ) {
        e.preventDefault()
        selectMany([...steps.keys()], false)
      }
    }
    document.addEventListener('keydown', handle)
    return () => document.removeEventListener('keydown', handle)
  })
  if (!graph)
    return <div role="alert">{t('Не удалось прочитать граф', 'Could not read graph')}</div>
  const { steps, groups, targets, container, outgoing } = graph
  const chosen = container.get(selected) ?? selected
  const first = [...steps.values()].find((x) => !!x.entry)?.id ?? steps.keys().next().value
  const current = steps.has(chosen) ? chosen : (first ?? '')
  const canInsertAfter = (id: string) => steps.get(id)?.type !== 'handoff_support'
  const stepId = panel?.type === 'step' ? panel.id : ''
  const block = shown.find((b) => b.id === stepId)
  const output = outgoing.get(stepId) ?? []
  const from = panel?.type === 'step' || panel?.type === 'choose' ? panel.from : undefined
  const ctx = { userId, serviceId, workflowId: row.id }
  const large = panel?.type === 'step' ? panel.large : undefined
  const primitive = panel?.type === 'step' ? (panel.newBlock ?? block) : undefined
  const creating = panel?.type === 'step' && !block
  const canEdit = !showingLive && !busy && !missing.length && !!types
  function choose(id: string) {
    if (panel?.type === 'step' && panel.id === id) return
    if (multi) {
      toggle(id)
      return
    }
    open(
      { type: 'step', fromDraft: !!draft, id, large: groups.get(id)?.kind, original: shown },
      () => setSelected(id),
    )
  }
  function travel(redo = false) {
    if (!canEdit || dirty || !draft || !(redo ? draft.future : draft.past).length) return
    reset(null)
    onWrite(history(draft, redo))
  }
  function selectMany(ids: string[], append: boolean) {
    if (!canEdit || dirty) return
    const next = new Set(append ? (multi ?? (stepId ? [stepId] : [])) : [])
    ids.forEach((id) => next.add(id))
    reset(null)
    setMulti(next)
  }
  function toggle(id: string) {
    if (!canEdit || dirty) return
    const next = new Set(multi ?? (stepId ? [stepId] : []))
    if (next.has(id)) next.delete(id)
    else next.add(id)
    reset(null)
    setMulti(next)
  }
  function remove(picked: Set<string>) {
    if (!canEdit || dirty || !graph || !picked.size || outdated) return
    const plan = planRemoval(data, graph, picked, locale, types)
    if (plan.unsafe)
      return notify.error(
        t(
          'Не удалось безопасно изменить входящие переходы.',
          'Unable to edit incoming paths safely.',
        ),
      )
    if (plan.questions.length) {
      reset({ type: 'delete', original: data, plan })
      setMulti(plan.nodes)
      return
    }
    finishRemoval(plan)
  }
  function finishRemoval(plan: ReturnType<typeof planRemoval>) {
    try {
      const focus = [...plan.joins.values()]
        .map((j) => j.automatic || answers.get(j.entry))
        .find(Boolean)
      const source = [...plan.joins.values()][0]?.inputs[0]?.source
      write(applyRemoval(plan, answers), focus || source || '')
    } catch {
      setError(t('Выберите переход для каждой ветки.', 'Choose where each path continues.'))
    }
  }
  function add(edge?: Port) {
    if (edge && readJSON(data.find((b) => b.id === edge.source)?.metadata ?? '') === undefined) {
      choose(container.get(edge.source) ?? edge.source)
      return
    }
    open({ type: 'choose', from: edge, original: data })
  }
  function selectType(kind: BasicKind | LargeKind, entry = false) {
    if (panel?.type !== 'choose' || !same(data, panel.original)) {
      setError(
        t('Граф изменился. Заново выберите переход.', 'The workflow changed. Select a path again.'),
      )
      return
    }
    const id = newId(kind)
    if (Object.hasOwn(names, kind))
      open({ type: 'step', fromDraft: !!draft, id, large: kind as LargeKind, from, original: data })
    else
      open({
        type: 'step',
        fromDraft: !!draft,
        id,
        newBlock: initial(kind as BasicKind, id, from?.target, entry),
        from,
        original: data,
      })
  }
  function write(blocks: GraphData, id: string) {
    const draftWasReplaced =
      panel?.type === 'step' &&
      (panel.fromDraft || draft) &&
      (!draft || !same(panel.original, draft.blocks))
    if (
      !canEdit ||
      draftWasReplaced ||
      (panel && 'original' in panel && !same(panel.original, data))
    ) {
      setError(t('Граф изменился. Откройте шаг заново.', 'The workflow changed. Reopen the step.'))
      return
    }
    if (changedHandoff(blocks, data))
      return notify.error(
        t(
          'Это изменит переход из блока «Передать сотруднику». Его можно удалить вместе со связанным блоком.',
          'This would change a staff handoff route. You can delete the handoff together with its destination.',
        ),
      )
    if (!same(blocks, data)) onWrite(edit(draft, data, blocks))
    setSelected(id)
    reset(null)
  }
  function apply(replacement: GraphData, removeIds: string[]) {
    if (panel?.type !== 'step' || !same(panel.original, data)) {
      setError(t('Граф изменился. Заново откройте шаг.', 'Graph changed. Reopen this step.'))
      return
    }
    try {
      write(replaceBlocks(data, removeIds, replacement, from), stepId)
    } catch {
      setError(t('Идентификатор шага уже занят.', 'Step ID already in use.'))
    }
  }
  function options(id: string): Port[] {
    const edges = outgoing.get(id) ?? []
    const group = groups.get(id)
    if (group)
      return group.next
        ? [{ ...group.next, target: '', label: t('Далее', 'Next') }, ...edges]
        : edges
    const block = data.find((b) => b.id === id)
    if (!block) return edges
    const available = ports(block, locale, true, componentPorts)
    if (steps.get(id)?.kind === 'component') return available
    const primary = available.find((e) => e.path[0] === 'next' || e.path[1] === 'success')
    return primary && !primary.target ? [primary, ...edges] : edges
  }
  const addAfter = (id: string) => {
    const edges = options(id)
    if (edges.length > 1) open({ type: 'branch', original: data, edges })
    else add(edges[0])
  }
  const prevTitle = from && steps.get(container.get(from.source) ?? from.source)
  const image = large
    ? glyphs[large]
    : (steps.get(stepId) ??
      (primitive && (primitive.type === 'command' || primitive.type === 'wait_message')
        ? 'start'
        : primitive && glyphs[primitive.type as BasicKind]))

  const nextTitle = from?.target && targets.get(from.target)
  const stepTitle = large
    ? t(...names[large])
    : (steps.get(stepId)?.title ??
      (primitive
        ? (
            {
              command: t('Команда', 'Command'),
              wait_message: t('Входящее сообщение', 'Incoming message'),
              send_message: t('Сообщение', 'Message'),
              condition: t('Условие', 'Condition'),
              set: t('Изменить переменные', 'Update variables'),
            } as Record<string, string>
          )[primitive.type]
        : ''))
  const unavailable = block && unavailableBlock(block, types, locale)
  const readonly = block && (unavailable || readJSON(block.metadata) === undefined)
  const heading =
    panel?.type === 'choose'
      ? t('Добавить блок', 'Add block')
      : panel?.type === 'branch'
        ? t('В какую ветку?', 'Which branch?')
        : panel?.type === 'resolve'
          ? t('Сравнить правки', 'Compare changes')
          : panel?.type === 'delete'
            ? t('Переходы после удаления', 'Paths after deletion')
            : stepTitle
  const badge =
    stale || outdated
      ? t('Сценарий изменился', 'Published workflow changed')
      : dirty
        ? t('Правка блока', 'Editing block')
        : !pending || showingLive
          ? t('Опубликовано', 'Published')
          : status === 'saving'
            ? t('Сохраняем…', 'Saving…')
            : status === 'memory'
              ? t('До перезагрузки', 'Until reload')
              : t('Черновик', 'Draft')
  const source = t('Опубликованная версия', 'Published version')
  const atRisk = !!draft && status === 'memory'
  const undo = t('Отменить правку', 'Undo'),
    redo = t('Повторить правку', 'Redo')
  const close = t('Закрыть', 'Close')
  const inspect = panel?.type === 'step'
  return (
    <div
      data-s1-editor=""
      className={css.editor}
      onKeyDown={(e) => {
        if (e.key === 'Escape' && multi && !e.defaultPrevented) {
          e.stopPropagation()
          e.preventDefault()
          reset(null)
          return
        }
        if (e.key === 'Escape' && panel && !e.defaultPrevented && !e.nativeEvent.isComposing) {
          e.stopPropagation()
          e.preventDefault()
          open(null)
        }
      }}
    >
      {confirmation}
      {active &&
        header &&
        createPortal(
          <>
            <div className={css.state} role="status">
              {showingLive ? (
                <button
                  className={css.secondary}
                  onClick={() => {
                    reset(null)
                    setLive(false)
                  }}
                >
                  <ArrowLeft size={15} />
                  {t('К черновику', 'Back to draft')}
                </button>
              ) : draft && !dirty ? (
                <DropdownMenu.Root modal={false}>
                  <DropdownMenu.Trigger
                    className={css.badge}
                    data-draft={pending}
                    data-warn={stale || atRisk}
                    disabled={busy}
                  >
                    {badge}
                    <ChevronDown size={14} />
                  </DropdownMenu.Trigger>
                  <DropdownMenu.Content
                    className={css.stateMenu}
                    align="end"
                    sideOffset={9}
                    collisionPadding={10}
                    onEscapeKeyDown={(e) => e.stopPropagation()}
                  >
                    <DropdownMenu.Label>
                      {atRisk
                        ? t('Правки исчезнут при перезагрузке.', 'Changes will be lost on reload.')
                        : t('Черновик сохранён в этом браузере.', 'Draft saved in this browser.')}
                    </DropdownMenu.Label>
                    {pending && row.live && (
                      <DropdownMenu.Item
                        onSelect={() => {
                          open(null, () => setLive(true))
                        }}
                      >
                        <Eye size={16} />
                        {source}
                      </DropdownMenu.Item>
                    )}
                    <DropdownMenu.Item
                      data-danger=""
                      onSelect={() => {
                        ask({
                          title: t('Удалить черновик?', 'Discard this draft?'),
                          description: row.live
                            ? t(
                                'Правки и их история исчезнут. Опубликованная версия сохранится.',
                                'Edits and their history will be lost. The published version will stay intact.',
                              )
                            : t(
                                'У этого сценария нет опубликованной версии. Он будет удалён вместе с историей правок.',
                                'This workflow has no published version. The workflow and its history will be deleted.',
                              ),
                          action: t('Удалить', 'Delete'),
                          proceed: () => {
                            reset(null)
                            onDiscard()
                          },
                        })
                      }}
                    >
                      <Trash2 size={16} />
                      {t('Удалить черновик', 'Discard draft')}
                    </DropdownMenu.Item>
                  </DropdownMenu.Content>
                </DropdownMenu.Root>
              ) : (
                <span className={css.badge} data-warn={stale || outdated} data-draft={dirty}>
                  {badge}
                </span>
              )}
            </div>

            {stale ? (
              <button
                disabled={busy || dirty || showingLive}
                className={css.primary}
                onClick={() => open({ type: 'resolve' })}
              >
                {t('Сравнить', 'Compare')}
              </button>
            ) : (
              <button
                className={css.primary}
                disabled={!canEdit || !pending || dirty || row.unavailable || !!row.unfinished}
                onClick={() => void onPublish(row)}
              >
                {busy ? t('Публикуем…', 'Publishing…') : t('Опубликовать', 'Publish')}
              </button>
            )}
          </>,
          header,
        )}
      {outdated && row.live && (
        <p role="status" className={css.notice}>
          {t(
            'Пока вы редактировали, сценарий изменился. Примените правку, чтобы сравнить версии, или закройте блок, чтобы увидеть обновление.',
            'The workflow changed while editing. Apply your edit to compare versions or close the block to see the update.',
          )}
        </p>
      )}
      {atRisk && (
        <p role="status" className={css.notice}>
          {t(
            'Последние изменения не сохранились в браузере и исчезнут при перезагрузке.',
            'Your latest changes could not be saved in this browser and will be lost on reload.',
          )}
        </p>
      )}
      <div className={css.body}>
        <div className={css.stage}>
          {active && <CopilotButton />}
          {steps.size ? (
            <Graph
              steps={steps}
              controls={{
                readonly: showingLive,
                fixedTools: showingLive,
                selected: current,
                choose,
                multi:
                  canEdit && !dirty && panel?.type !== 'delete'
                    ? { ids: multi, toggle, select: selectMany }
                    : multi
                      ? { ids: multi, toggle: () => {}, select: () => {} }
                      : undefined,
                tools: (
                  <>
                    <span className={css.divider} />
                    <button
                      title={undo + ' · Ctrl/⌘ Z'}
                      aria-keyshortcuts="Control+Z Meta+Z"
                      aria-label={undo}
                      className={css.icon}
                      disabled={!draft?.past.length || !canEdit || dirty}
                      onClick={() => {
                        travel()
                      }}
                    >
                      <Undo2 size={16} />
                    </button>
                    <button
                      title={redo + ' · Ctrl/⌘ Shift Z'}
                      aria-keyshortcuts="Control+Shift+Z Meta+Shift+Z Control+Y"
                      aria-label={redo}
                      className={css.icon}
                      disabled={!draft?.future.length || !canEdit || dirty}
                      onClick={() => {
                        travel(true)
                      }}
                    >
                      <Redo2 size={16} />
                    </button>
                    <span className={css.divider} />
                    <button
                      className={css.icon}
                      disabled={!canEdit || dirty}
                      aria-pressed={!!multi}
                      title={t(
                        'Выделить блоки · Shift + клик или рамка',
                        'Select blocks · Shift + click or drag',
                      )}
                      aria-label={t('Выделить блоки', 'Select blocks')}
                      onClick={() =>
                        multi ? reset(null) : selectMany(stepId ? [stepId] : [], false)
                      }
                    >
                      <SquareDashedMousePointer size={16} />
                    </button>
                    {multi ? (
                      <>
                        <button
                          className={css.remove}
                          title={t('Удалить выбранные блоки', 'Delete selected blocks')}
                          disabled={!multi.size || panel?.type === 'delete' || !canEdit}
                          onClick={() => remove(multi)}
                        >
                          <Trash2 size={15} />
                          {t('Удалить', 'Delete')} · {multi.size}
                        </button>
                        <button
                          className={css.icon}
                          aria-label={t('Снять выделение', 'Clear selection')}
                          onClick={() => reset(null)}
                        >
                          <X size={15} />
                        </button>
                      </>
                    ) : (
                      <button
                        className={css.add}
                        disabled={!canEdit || dirty || !canInsertAfter(current)}
                        onClick={() => addAfter(current)}
                      >
                        <Plus size={15} strokeWidth={2} />
                        {t('Блок', 'Block')}
                      </button>
                    )}
                  </>
                ),
                canInsertAfter,
                addLast:
                  !multi &&
                  canEdit &&
                  !dirty &&
                  canInsertAfter(current) &&
                  options(current).length > 0
                    ? addAfter
                    : undefined,
                insert:
                  !canEdit || dirty || multi
                    ? undefined
                    : (id, index) => {
                        const edge = outgoing.get(id)?.[index]
                        if (edge && canEdit) add(edge)
                      },
              }}
            />
          ) : (
            <div className={css.blank}>
              <h2>{t('Что запустит сценарий?', 'What starts this workflow?')}</h2>
              <div className={css.row}>
                <button
                  className={css.secondary}
                  disabled={!canEdit || !draft?.past.length}
                  onClick={() => travel()}
                >
                  <Undo2 size={15} />
                  {undo}
                </button>
                <button
                  className={css.secondary}
                  disabled={!canEdit || !draft?.future.length}
                  onClick={() => travel(true)}
                >
                  <Redo2 size={15} />
                  {redo}
                </button>
              </div>
              <button disabled={!canEdit} className={css.primary} onClick={() => add()}>
                {t('Добавить вход', 'Add entry')}
              </button>
            </div>
          )}
        </div>
        {panel && (
          <aside
            className={css.rail}
            ref={rail}
            aria-label={heading}
            key={panel.type + stepId + JSON.stringify(from?.path)}
          >
            <div className={css.railHeader}>
              {creating && (
                <button
                  className={css.icon}
                  title={t('К списку блоков', 'Back to blocks')}
                  aria-label={t('К списку блоков', 'Back to blocks')}
                  onClick={() => add(from)}
                >
                  <ArrowLeft size={17} />
                </button>
              )}
              {inspect && image && <BlockIcon kind={image} size={28} />}
              <h2>{heading}</h2>
              {dirty && (
                <small
                  title={t(
                    'Ввод останется до перезагрузки. Другие его не видят.',
                    'Input stays private until reload.',
                  )}
                >
                  {t('Не применено', 'Not applied')}
                </small>
              )}
              {active && <CopilotButton compact />}
              {inspect && !creating && !dirty && (
                <button
                  className={css.icon}
                  title={t('Удалить блок', 'Delete block')}
                  aria-label={t('Удалить блок', 'Delete block')}
                  disabled={!canEdit}
                  onClick={() => remove(new Set([stepId]))}
                >
                  <Trash2 size={16} />
                </button>
              )}
              <button
                className={css.icon}
                disabled={busy}
                onClick={() => open(null)}
                title={close}
                aria-label={close}
              >
                <X size={16} />
              </button>
            </div>
            <div className={css.fields}>
              {panel.type === 'branch' && (
                <div className={css.catalog}>
                  {panel.edges.map((port, i) => {
                    const to = targets.get(port.target)
                    const missingTarget = port.target && !to
                    return (
                      <button key={i} className={css.item} onClick={() => add(port)}>
                        {!missingTarget && <BlockIcon kind={to ?? 'end'} />}
                        <span>
                          {port.label}
                          <small>
                            {to ? titleOf(to) : port.target || emptyDestination(t, 'end').label}
                          </small>
                        </span>
                        <ChevronRight size={15} />
                      </button>
                    )
                  })}
                </div>
              )}
              {panel.type === 'choose' && (
                <>
                  {prevTitle && (
                    <div className={css.where}>
                      <span>{t('После', 'After')}</span>
                      <b title={titleOf(prevTitle)}>
                        {prevTitle.title}
                        {prevTitle.routes.length > 1 ? ' · ' + from?.label : ''}
                      </b>
                      {nextTitle && (
                        <>
                          <span>{t('Перед', 'Before')}</span>
                          <b title={titleOf(nextTitle)}>{nextTitle.title}</b>
                        </>
                      )}
                    </div>
                  )}
                  <Picker from={from} types={types} onSelect={selectType} entry={!steps.size} />
                  {from && (
                    <button className={css.secondary} onClick={() => add()}>
                      <Plus size={15} />
                      {t('Отдельный блок или вход', 'Separate block or entry')}
                    </button>
                  )}
                </>
              )}
              {panel.type === 'delete' && (
                <>
                  <p className={css.note}>
                    {t(
                      'Какой блок должен идти следующим?',
                      'Choose where to continue after deletion.',
                    )}
                  </p>
                  {panel.plan.questions.map((q) => {
                    const step = steps.get(q.entry)
                    if (!step) return null
                    const select = (value: string) =>
                      setAnswers((prev) => new Map(prev).set(q.entry, value))
                    const allowed = removalOptions(panel.plan, q, answers)
                    const show = q.exits.length <= 5 ? q.exits.filter((id) => allowed.has(id)) : []
                    const options = new Map([...allowed].filter(([id]) => !show.includes(id)))
                    const value = answers.get(q.entry) ?? ''
                    return (
                      <div key={q.entry} className={css.paths}>
                        <b>{titleOf(step)}</b>
                        {show.map((id) => {
                          const target = panel.plan.options.get(id)
                          const via = outgoing.get(q.entry)?.find((p) => p.target === id)
                          return (
                            <button
                              key={id}
                              type="button"
                              aria-pressed={value === id}
                              onClick={() => select(id)}
                            >
                              {via && <small>{via.label}</small>}
                              {destinationLabel(target, target?.title ?? '')}
                            </button>
                          )
                        })}
                        {!!options.size && (
                          <Target
                            options={options}
                            value={show.includes(value) ? '' : value}
                            label={
                              show.length
                                ? t('Другой блок', 'Another block')
                                : t('Продолжить с', 'Continue with')
                            }
                            empty="required"
                            onChange={select}
                          />
                        )}
                      </div>
                    )
                  })}
                  {!same(panel.original, data) && (
                    <p className={css.error}>
                      {t(
                        'Сценарий изменился. Выберите блоки заново.',
                        'The workflow changed. Select blocks again.',
                      )}
                    </p>
                  )}
                  <button
                    className={css.danger}
                    disabled={
                      !canEdit ||
                      !same(panel.original, data) ||
                      panel.plan.questions.some((q) => !answers.get(q.entry))
                    }
                    onClick={() => finishRemoval(panel.plan)}
                  >
                    <Trash2 size={15} />
                    {t('Удалить', 'Delete')} · {panel.plan.nodes.size}
                  </button>
                </>
              )}
              {inspect && (
                <ScenarioCommands catalog={scenarioCommands} workflowId={row.id} blocks={shown}>
                  {!canEdit || readonly ? (
                    <div className={css.form}>
                      {readonly && (
                        <p className={css.warning}>
                          {unavailable ||
                            t(
                              'Невозможно прочитать настройки блока.',
                              'Cannot read block settings.',
                            )}
                        </p>
                      )}
                      {steps.get(stepId)?.details.map((field, i) => (
                        <div key={i} className={css.field}>
                          <small>{field.name}</small>
                          <span>{field.value}</span>
                        </div>
                      ))}
                      {steps.get(stepId)?.routes.map((route, i) => {
                        const target = steps.get(route.target)
                        return (
                          target && (
                            <button
                              key={i}
                              className={css.secondary}
                              onClick={() => choose(target.id)}
                            >
                              <BlockIcon kind={target} />
                              {route.label} · {titleOf(target)}
                              <ChevronRight size={15} />
                            </button>
                          )
                        )
                      })}
                    </div>
                  ) : large ? (
                    <LargeBlockForm
                      {...ctx}
                      types={types}
                      kind={large}
                      id={stepId}
                      blocks={data}
                      insertion={from}
                      initialNext={from?.target}
                      resume={form?.large}
                      checkedMentions={form?.checkedMentions}
                      capture={(value, checkedMentions) =>
                        onForm({ panel, large: value, checkedMentions })
                      }
                      onDirtyChange={track}
                      onApply={apply}
                      onCancel={() => reset(null)}
                    />
                  ) : (
                    primitive && (
                      <Primitive
                        {...ctx}
                        block={primitive}
                        componentPorts={componentPorts}
                        onNext={
                          !creating &&
                          !dirty &&
                          canEdit &&
                          !output.length &&
                          options(stepId).length > 0
                            ? () => addAfter(stepId)
                            : undefined
                        }
                        options={targets}
                        blocks={from ? redirect(data, from, stepId) : data}
                        resume={form?.primitive}
                        capture={(value) => {
                          if (dirty) onForm({ panel, primitive: value })
                        }}
                        onDirtyChange={track}
                        onApply={(result) => apply(result, block ? [stepId] : [])}
                        onCancel={() => reset(null)}
                      />
                    )
                  )}
                </ScenarioCommands>
              )}
              {panel.type === 'resolve' &&
                draft &&
                (row.live ? (
                  <Resolve
                    serviceId={serviceId}
                    draft={draft}
                    live={row.live}
                    missing={missing}
                    onResolve={(d) => {
                      onWrite(d)
                      reset(null)
                    }}
                  />
                ) : (
                  <p>
                    {t(
                      'Опубликованный сценарий больше недоступен. Черновик остался у вас.',
                      'The published workflow is unavailable. Your draft is still here.',
                    )}
                  </p>
                ))}
              {error && (
                <p role="alert" className={css.error}>
                  {error}
                </p>
              )}
            </div>
          </aside>
        )}
      </div>
    </div>
  )
}
