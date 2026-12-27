import { Select as StudioSelect } from '@/studio/Select'
import { ServiceVariables } from './cel/ServiceVariables'
import { skipToken, useQueries, useQuery, useQueryClient } from '@tanstack/react-query'
import { ScenarioTabs } from './ScenarioTabs'
import { publishedCommands, scenarioName } from './scenarioCommands'
import { useLayoutEffect, useMemo, useRef, useState } from 'react'
import type { WorkflowDto, WorkflowBlockDto } from 's1-ui-api'
import { workflowsApi, workflowBlocksApi } from '@/studio/api'
import { useLocale, type Locale } from '@/studio/locale'
import { Icon } from '../Icon'
import { StudioLink } from '../StudioLink'
import { ResponseError } from 's1-ui-api'
import { notify } from '../Notifications'
import { CopilotButton } from './CopilotButton'
import { Editor, type FormBuffer } from './Editor'
import { useLibrary } from './useLibrary'
import { publicationProblem } from './catalog'
import { inspectExpressions } from './cel/inspect'
import { verifyDependencies } from './dependencies.ts'
import { publishOne, rejection } from './release'
import {
  inspectPlan,
  editableDraft,
  indexComponentPorts,
  commandPattern,
  createBlock,
  edit,
  same,
  newId,
  metadata,
  type Surface,
} from './lifecycle'
import ui from './Editor.module.css'
import {
  GraphLoading,
  LibraryControls,
  RowLoading,
  ScenarioHeading,
  ScenariosLoading,
} from './ScenariosLoading'
import { project } from './projection'
import css from './Scenarios.module.css'

type Props = {
  ownerId: string
  serviceId: string
  workflowId?: string
  onSelect: (id?: string, replace?: boolean) => void
  onMenu: () => void
}
const russianPlural = new Intl.PluralRules('ru')

function blockCount(count: number, locale: Locale) {
  if (locale === 'en') return count + (count === 1 ? ' block' : ' blocks')
  const plural = russianPlural.select(count)
  return count + (plural === 'one' ? ' блок' : plural === 'few' ? ' блока' : ' блоков')
}

export function Scenarios(props: Props) {
  return <Workspace key={props.ownerId + '/' + props.serviceId} {...props} />
}

function Workspace({ serviceId, ownerId: userId, workflowId: current, onSelect, onMenu }: Props) {
  const { locale, t } = useLocale()
  const client = useQueryClient()
  // The URL selects the graph. Only tab membership belongs to this workspace.
  const tabKey = useMemo(() => ['studio', userId, serviceId, 'scenario-tabs'], [userId, serviceId])
  const { data: opened = [] } = useQuery<string[]>({
    queryKey: tabKey,
    queryFn: skipToken,
    initialData: [],
    gcTime: Infinity,
  })
  const [search, setSearch] = useState('')
  const list = useQuery({
    queryKey: ['studio', userId, serviceId, 'scenarios'],
    enabled: Boolean(serviceId && userId),
    refetchOnWindowFocus: true,
    queryFn: async ({ signal }) => {
      const result = await workflowsApi.listWorkflows({ userId }, { signal })
      return result.workflows.filter((item) => item.serviceId === serviceId)
    },
  })
  const items = list.data ?? []
  const graphs = useQueries({
    queries: items.map(({ workflowId }) => ({
      queryKey: ['studio', userId, serviceId, 'scenarios', workflowId],
      staleTime: 30_000,
      refetchOnWindowFocus: true,
      queryFn: async ({ signal }: { signal: AbortSignal }) => {
        const result = await workflowBlocksApi.listWorkflowBlocks(
          { userId, workflowId },
          { signal },
        )
        if (result.serviceId !== serviceId || !Array.isArray(result.blocks))
          throw new Error('Invalid graph')
        return result.blocks
      },
    })),
  })

  const ready = !list.isPending && graphs.every((g) => !g.isPending)
  const graphUpdates = graphs.map((g) => g.dataUpdatedAt).join(',')
  const live = useMemo(() => {
    const map = new Map<string, WorkflowBlockDto[]>()
    list.data?.forEach(({ workflowId }) => {
      const value = client.getQueryData<WorkflowBlockDto[]>([
        'studio',
        userId,
        serviceId,
        'scenarios',
        workflowId,
      ])
      if (value) map.set(workflowId, value)
    })
    return map
  }, [list.data, ready, client, userId, serviceId, graphUpdates])
  const {
    book,
    write,
    error: storageError,
    currentDraft,
    published: clearPublishedDraft,
  } = useLibrary(userId, serviceId, ready, live)
  const manifest = useQuery({
    queryKey: ['studio', userId, serviceId, 'manifest'],
    queryFn: ({ signal }) =>
      workflowBlocksApi.getWorkflowManifest({ serviceId, userId }, { signal }),
    staleTime: 60_000,
    retry: false,
  })
  const types = useMemo(
    () => (manifest.data ? new Set(manifest.data.blockTypes.map((b) => b.type)) : undefined),
    [manifest.data],
  )
  const componentPorts = useMemo(
    () => indexComponentPorts(manifest.data?.components),
    [manifest.data?.components],
  )
  const canCreate = !list.isError && (types?.has('command') || types?.has('wait_message'))
  const [header, setHeader] = useState<HTMLDivElement | null>(null)
  const [creating, start] = useState(false)
  const [focus, setFocus] = useState<{ id: string; step?: string; add?: boolean }>()
  const formKey = ['studio', userId, serviceId, 'unapplied']
  const { data: forms } = useQuery<Map<string, FormBuffer>>({
    queryKey: formKey,
    queryFn: skipToken,
    gcTime: Infinity,
    initialData: new Map(),
  })
  function remember(id: string, form?: FormBuffer) {
    client.setQueryData<Map<string, FormBuffer>>(formKey, (old) => {
      const next = new Map(old)
      if (form) next.set(id, form)
      else next.delete(id)
      return next
    })
  }
  const posting = ['studio', userId, serviceId, 'publishing']
  const { data: busy = false } = useQuery<boolean>({
    queryKey: posting,
    queryFn: skipToken,
    gcTime: Infinity,
    initialData: false,
  })
  const [unconfirmed, setUnconfirmed] = useState<{
    id: string
    sent: NonNullable<Surface['draft']>
  }>()
  const [message, setMessage] = useState('')
  const [failedStep, setFailedStep] = useState<{ id: string; step: string }>()
  function clearError() {
    setMessage('')
    setFailedStep(undefined)
  }
  useLayoutEffect(clearError, [current])
  // A later successful GET can resolve a lost response, even for drafts
  // held in memory. A newer edit in another tab must survive that GET.
  useLayoutEffect(() => {
    if (!unconfirmed) return
    const { id, sent } = unconfirmed
    if (book?.get(id)?.draft !== sent) {
      setUnconfirmed(undefined)
    } else if (same(live.get(id) ?? null, sent.blocks)) {
      setUnconfirmed(undefined)
      clearError()
      void clearPublishedDraft(id, sent)
      notify.success(t('Сценарий опубликован', 'Workflow published'))
    }
  }, [book, live, unconfirmed, clearPublishedDraft])
  const drawer = useRef<HTMLDialogElement>(null)
  useLayoutEffect(() => {
    if (creating) drawer.current?.showModal()
    else drawer.current?.close()
  }, [creating])
  const failure = t('Не удалось загрузить сценарии', 'Couldn’t load workflows')
  const retry = t('Повторить', 'Retry')
  const error = t('Не удалось загрузить этапы', 'Couldn’t load steps')
  const corrupt = t('Не удалось прочитать граф', 'Couldn’t read graph')
  const ids = useMemo(
    () =>
      new Set([
        ...(list.data ?? []).map((r) => r.workflowId),
        ...(book?.keys() ?? []),
        ...(forms?.keys() ?? []),
      ]),
    [list.data, book, forms],
  )
  const [presentations] = useState(
    () => new WeakMap<WorkflowBlockDto[], { locale: Locale; view: ReturnType<typeof project> }>(),
  )
  function preview(value: WorkflowBlockDto[]) {
    const old = presentations.get(value)
    if (old?.locale === locale) return old.view?.steps
    const view = project(value, locale)
    presentations.set(value, { locale, view })
    return view?.steps
  }
  const rows = [...ids].map((id, index) => {
    const query = graphs[index]
    const entry = book?.get(id)
    const form = forms?.get(id)
    const published = query?.data ?? null
    // Legacy references that failed to resolve cannot be compared as empty blocks.
    const draft = entry?.missing.length ? entry.draft : editableDraft(entry?.draft, published)
    const value = draft?.blocks ?? published ?? form?.panel.original
    const steps = value ? preview(value) : null
    const unavailable = !!(
      list.isError ||
      query?.isError ||
      (!published && draft?.base !== null) ||
      !steps
    )
    const blocks = steps ? [...steps.values()] : []
    const entries = blocks.filter((step) => step.entry)
    const command = entries.some((step) => step.type === 'command')
    const incoming = entries.some((step) => step.type === 'wait_message')
    const title = scenarioName(entries) || t('Без названия', 'Untitled')
    const trigger =
      command && incoming
        ? t('Команда или сообщение', 'Command or message')
        : command
          ? t('Команда', 'Command')
          : incoming
            ? t('Сообщение', 'Message')
            : steps
              ? t('Нет точки входа', 'No entry point')
              : ''
    const pending = !!query?.isPending && !draft
    const changed = !!draft && !same(draft.blocks, draft.base)
    const subtitle = form
      ? t('Не применено', 'Unapplied')
      : unavailable
        ? error
        : !steps
          ? corrupt
          : blocks.some((step) => step.invalid)
            ? t('Ошибка в графе', 'Graph error')
            : changed
              ? entry?.status === 'memory'
                ? t('До перезагрузки', 'Until reload')
                : t('Черновик', 'Draft')
              : blockCount(steps.size, locale)
    return {
      id,
      title,
      subtitle,
      trigger,
      steps,
      query,
      pending,
      draft,
      live: published,
      unavailable,
      entry,
      form,
      unfinished: !!form,
    }
  })
  const byId = new Map(rows.map((row) => [row.id, row]))
  const published = useMemo(() => publishedCommands(live, locale), [live, locale])
  const scenarioCommands = list.isError
    ? []
    : graphs.some((query) => query.isError)
      ? published.filter((entry) => !byId.get(entry.workflowId)?.query?.isError)
      : published
  const tabIds = useMemo(() => {
    if (!list.data || !book) return opened
    const valid = opened.filter((id) => ids.has(id))
    if (current && ids.has(current) && !valid.includes(current)) return [...valid, current]
    return valid.length === opened.length ? opened : valid
  }, [list.data, opened, current, book, ids])
  const tabs = tabIds.flatMap((id) => byId.get(id) ?? [])
  const active = current && byId.get(current)
  const filtered = rows.filter(
    (row) =>
      row.pending ||
      [row.title, row.trigger].join(' ').toLowerCase().includes(search.trim().toLowerCase()),
  )
  useLayoutEffect(() => {
    if (tabIds !== opened) client.setQueryData(tabKey, tabIds)
  }, [client, opened, tabIds, tabKey])
  function open(id: string) {
    const graph = byId.get(id)?.query
    if (graph?.isStale && !graph.isFetching) void graph.refetch()
    if (id !== current) onSelect(id)
  }
  function close(id: string) {
    const index = tabIds.indexOf(id)
    client.setQueryData(
      tabKey,
      tabIds.filter((value) => value !== id),
    )
    if (id === current) onSelect(tabIds[index + 1] ?? tabIds[index - 1], true)
  }
  const key = ['studio', userId, serviceId, 'scenarios']
  async function read(workflowId: string) {
    const fresh: RequestInit = { cache: 'no-store', redirect: 'error' }
    if (!live.has(workflowId)) {
      const response = await workflowsApi.listWorkflows({ userId }, fresh)
      if (!response.workflows.some((item) => item.workflowId === workflowId)) return null
    }
    const value = await workflowBlocksApi.listWorkflowBlocks({ userId, workflowId }, fresh)
    if (value.serviceId !== serviceId || !Array.isArray(value.blocks)) throw Error('Missing graph')
    return value.blocks
  }
  async function publish(row: Surface) {
    if (
      client.getQueryData(posting) ||
      row.unfinished ||
      !row.draft ||
      same(row.draft.blocks, row.live) ||
      !types
    )
      return false
    clearError()
    if (currentDraft(row.id) !== row.draft) {
      setMessage(t('Черновик изменился в другой вкладке.', 'Draft changed in another tab.'))
      return false
    }
    setUnconfirmed(undefined)
    client.setQueryData(posting, true)
    let rejectionText = ''
    try {
      // Only the active draft is published. Other drafts cannot supply its entry points.
      const graphError = inspectPlan(rows, new Set([row.id]), locale).find(
        (i) => i.severity === 'error',
      )
      const failed =
        graphError ??
        publicationProblem(row.draft.blocks, row.live, types, locale) ??
        inspectExpressions(row.draft.blocks, locale, row.live ?? undefined).find(
          (i) => i.severity === 'error',
        ) ??
        (await verifyDependencies({ userId, serviceId, blocks: row.draft.blocks, locale })).find(
          (i) => i.severity === 'error',
        )
      if (failed) {
        setMessage(failed.message)
        if (failed.blockId)
          setFailedStep({ id: graphError?.workflowId ?? row.id, step: failed.blockId })
        return false
      }
      const sentDraft = row.draft
      const outcome = await publishOne(row, {
        read,
        write: async (workflowId, blocks) => {
          if (currentDraft(row.id) !== sentDraft) return 'refused'
          try {
            const result = await workflowsApi.publishWorkflowGraph({
              userId,
              workflowId,
              publishWorkflowGraphRequest: { serviceId, blocks },
            })
            return result.workflowId === workflowId && result.serviceId === serviceId
              ? 'ok'
              : 'unknown'
          } catch (e) {
            if (
              e instanceof ResponseError &&
              [400, 401, 403, 404, 409, 422].includes(e.response.status)
            ) {
              const reason = rejection(
                e.response.status,
                e.response.status === 422 ? await e.response.json().catch(() => null) : null,
                blocks,
                locale,
              )
              rejectionText = reason.message + ' ' + t('Черновик оставлен.', 'Draft retained.')
              if (reason.step) setFailedStep({ id: workflowId, step: reason.step })
              return 'refused'
            }
            return 'unknown'
          }
        },
      })
      if (outcome === 'confirmed' || outcome === 'identical') {
        await Promise.all(
          [key, [...key, row.id]].map((queryKey) =>
            client.cancelQueries({ queryKey, exact: true }),
          ),
        )
        client.setQueryData([...key, row.id], sentDraft.blocks)
        client.setQueryData<WorkflowDto[]>(key, (old = []) =>
          old.some((item) => item.workflowId === row.id)
            ? old
            : [...old, { workflowId: row.id, serviceId }],
        )
        await clearPublishedDraft(row.id, sentDraft)
        notify.success(
          outcome === 'confirmed'
            ? t('Сценарий опубликован', 'Workflow published')
            : t('Эта версия уже опубликована', 'This version is already published'),
        )
      } else {
        if (outcome === 'unknown') setUnconfirmed({ id: row.id, sent: sentDraft })
        setMessage(
          {
            changed: t(
              'Сценарий изменился. Сравните правки перед публикацией.',
              'The workflow changed. Compare edits before publishing.',
            ),
            offline: t(
              'Не удалось загрузить сценарии. Повторите попытку.',
              'Cannot verify workflows. Nothing was submitted.',
            ),
            refused:
              rejectionText ||
              t(
                'Черновик изменился. Проверьте правки перед публикацией.',
                'Draft changed before submission. Review it again.',
              ),
            unknown: t(
              'Не удалось подтвердить публикацию. Черновик остался у вас.',
              'Could not confirm publication. Your draft was kept.',
            ),
          }[outcome],
        )
      }
      if (outcome !== 'offline') {
        void client.invalidateQueries({ queryKey: [...key, row.id], exact: true })
        if (!row.live || outcome === 'changed' || outcome === 'unknown')
          void client.invalidateQueries({ queryKey: key, exact: true })
      }
      return outcome === 'confirmed' || outcome === 'identical'
    } catch {
      setMessage(
        t(
          'Не удалось опубликовать сценарий. Проверьте подключение.',
          'Could not publish the workflow. Check your connection.',
        ),
      )
      return false
    } finally {
      client.setQueryData(posting, false)
    }
  }
  if (list.isPending || !book || (current && !active && list.isFetching && !list.isError)) {
    return <ScenariosLoading editor={Boolean(current)} onMenu={onMenu} onBack={() => onSelect()} />
  }

  return (
    <section
      className={css.workspace}
      onKeyDown={(event) => {
        if (
          current &&
          !creating &&
          event.key === 'Escape' &&
          !event.defaultPrevented &&
          !event.nativeEvent.isComposing
        )
          onSelect()
      }}
    >
      {active ? (
        <header className={css.editorTop}>
          <ScenarioTabs
            serviceId={serviceId}
            rows={rows}
            tabs={tabs}
            current={active.id}
            open={open}
            close={close}
            create={busy || !canCreate ? undefined : () => start(true)}
            reorder={(ids) => client.setQueryData(tabKey, ids)}
            back={() => onSelect()}
          />
          <div className={css.headerActions} ref={setHeader} />
        </header>
      ) : (
        <ScenarioHeading onMenu={onMenu}>
          <button className={ui.primary} disabled={busy || !canCreate} onClick={() => start(true)}>
            <Icon name="plus" size={16} />
            {t('Создать', 'Create')}
          </button>
        </ScenarioHeading>
      )}
      {(!active || !active.steps) && <CopilotButton />}
      {manifest.isError && !types && (
        <div className={css.notice} role="alert">
          {t('Не удалось загрузить список блоков.', 'Could not load the block list.')}{' '}
          <button onClick={() => void manifest.refetch()}>{retry}</button>
        </div>
      )}
      {message && (
        <div role="alert" className={css.notice}>
          {message}{' '}
          {failedStep && byId.has(failedStep.id) && (
            <button
              onClick={() => {
                setFocus(failedStep)
                open(failedStep.id)
                setMessage('')
              }}
            >
              {t('К шагу', 'Go to step')}
            </button>
          )}{' '}
          <button onClick={() => setMessage('')}>{t('Закрыть', 'Dismiss')}</button>
        </div>
      )}
      {storageError && (
        <div role="alert" className={css.notice}>
          {t('Не удалось восстановить часть черновиков.', 'Some drafts could not be restored.')}
        </div>
      )}
      {list.isError && (
        <div className={css.notice} role="alert">
          {failure} <button onClick={() => void list.refetch()}>{retry}</button>
        </div>
      )}
      {current && !active && (
        <div className={css.blank}>
          {!list.isError && (
            <h2 role="alert">
              {t('Сценарий недоступен в этом сервисе', 'Workflow unavailable in this service')}
            </h2>
          )}
          <button className={css.returnLink} onClick={() => onSelect(undefined, true)}>
            <Icon name="back" size={16} />
            {t('Все сценарии', 'All workflows')}
          </button>
        </div>
      )}
      {!current && (
        <div className={css.scroll}>
          {list.isSuccess && !rows.length && (
            <div className={css.blank}>
              <span className={css.itemIcon}>
                <Icon name="workflow" size={20} />
              </span>
              <h2>{t('В этом сервисе пока нет сценариев', 'No workflows in this service yet')}</h2>
            </div>
          )}
          {!!rows.length && (
            <div className={css.library}>
              <LibraryControls search={search} onSearch={setSearch} />
              <div>
                {filtered.some((row) => row.pending) && (
                  <span role="status" aria-label={t('Загрузка сценариев', 'Loading workflows')} />
                )}
                {filtered.map(({ id, subtitle, title, trigger, pending }, index) =>
                  pending ? (
                    <RowLoading key={id} index={index} />
                  ) : (
                    <StudioLink
                      key={id}
                      serviceId={serviceId}
                      route={{ section: 'scenarios', workflowId: id }}
                      className={css.line}
                      onFollow={() => open(id)}
                    >
                      <span className={css.flowTitle}>
                        <span className={css.itemIcon}>
                          <Icon name="workflow" size={18} />
                        </span>
                        <span className={css.description}>
                          <b title={title} className={css.cut}>
                            {title}
                          </b>
                          {trigger && <span>{subtitle}</span>}
                        </span>
                      </span>
                      <span className={css.trigger}>{trigger || subtitle}</span>
                      <Icon name="r" size={15} />
                    </StudioLink>
                  ),
                )}
                {!filtered.length && (
                  <p className={css.empty}>
                    {t('Сценариев по этому запросу нет', 'No matching workflows')}
                  </p>
                )}
              </div>
            </div>
          )}
        </div>
      )}
      <ServiceVariables
        blocks={rows.filter((r) => !r.unavailable).map((r) => r.draft?.blocks ?? r.live ?? [])}
      >
        {tabs.map((row) => (
          <div key={row.id} className={css.panel} hidden={row.id !== current}>
            {row.unavailable && (
              <div className={css.notice} role="alert">
                {row.query?.isError
                  ? error
                  : !row.live && (row.form || row.draft)
                    ? t(
                        'Нет доступа к опубликованной версии. Ваши правки сохранены.',
                        'No access to the published version. Your edits were kept.',
                      )
                    : corrupt}{' '}
                <button onClick={() => void (row.query?.refetch() ?? list.refetch())}>
                  {retry}
                </button>
              </div>
            )}
            {row.pending && <GraphLoading />}
            {row.steps && (
              <Editor
                row={row}
                scenarioCommands={scenarioCommands}
                form={row.form}
                onForm={(form) => remember(row.id, form)}
                userId={userId}
                serviceId={serviceId}
                active={row.id === current}
                focus={focus?.id === row.id ? focus : undefined}
                status={row.entry?.status}
                missing={row.entry?.missing ?? []}
                types={types}
                componentPorts={componentPorts}
                onWrite={(d) => {
                  if (client.getQueryData(posting)) return
                  clearError()
                  void write(row.id, d)
                }}
                onDiscard={() => {
                  if (client.getQueryData(posting) || currentDraft(row.id) !== row.draft) return
                  if (!row.live) close(row.id)
                  clearError()
                  void write(row.id, null)
                }}
                header={header}
                onPublish={publish}
                busy={busy}
              />
            )}
          </div>
        ))}
        <dialog
          ref={drawer}
          className={ui.drawer}
          onCancel={(e) => {
            e.preventDefault()
            start(false)
          }}
        >
          {creating && types && (
            <Create
              types={types}
              rows={rows}
              onClose={() => start(false)}
              onCreate={(blocks) => {
                const id = crypto.randomUUID()
                void write(id, edit(undefined, null, blocks))
                start(false)
                setFocus({ id, step: blocks[0].id, add: true })
                open(id)
              }}
            />
          )}
        </dialog>
      </ServiceVariables>
    </section>
  )
}

function Create({
  types,
  rows,
  onCreate,
  onClose,
}: {
  types: Set<string>
  rows: Surface[]
  onCreate: (blocks: WorkflowBlockDto[]) => void
  onClose: () => void
}) {
  const { t } = useLocale()
  const [command, setCommand] = useState('/')
  const [incoming, setIncoming] = useState(!types.has('command'))
  const [issue, setIssue] = useState('')
  function create() {
    const name = command.trim()
    if (!incoming && !commandPattern.test(name))
      return setIssue(
        t(
          'Начните с /. Затем от 1 до 32 строчных латинских букв, цифр или знаков _.',
          'Use / and 1–32 lowercase letters, digits or underscores.',
        ),
      )
    const used = rows.some((r) =>
      [...(r.draft?.blocks ?? []), ...(r.live ?? [])].some(
        (b) =>
          metadata(b).scope === 'entry' &&
          (incoming
            ? b.type === 'wait_message'
            : b.type === 'command' && metadata(b).command === name),
      ),
    )
    if (used) return setIssue(t('Этот вход уже занят в сервисе.', 'This entry is already in use.'))
    onCreate([
      createBlock(incoming ? 'wait_message' : 'command', newId('start'), {
        scope: 'entry',
        ...(!incoming ? { command: name } : {}),
      }),
    ])
  }
  return (
    <form
      className={ui.form}
      onSubmit={(e) => {
        e.preventDefault()
        create()
      }}
    >
      <div className={ui.between}>
        <h2>{t('Новый сценарий', 'New workflow')}</h2>
        <button
          type="button"
          className={ui.icon}
          aria-label={t('Закрыть', 'Close')}
          onClick={onClose}
        >
          <Icon name="x" />
        </button>
      </div>
      {types.has('command') && types.has('wait_message') && (
        <label className={ui.field}>
          {t('Как начинается', 'Starts with')}
          <StudioSelect
            value={incoming ? 'message' : 'command'}
            onChange={(e) => {
              setIncoming(e.target.value === 'message')
              setIssue('')
            }}
          >
            <option value="command">{t('Команда', 'Command')}</option>
            <option value="message">{t('Входящее сообщение', 'Incoming message')}</option>
          </StudioSelect>
        </label>
      )}
      {incoming ? (
        <p>
          {t(
            'Если нет подходящего ожидания, первое сообщение сразу станет ответом.',
            'When no wait matches, the first message becomes the reply.',
          )}
        </p>
      ) : (
        <label className={ui.field}>
          {t('Команда', 'Command')}
          <input
            autoFocus
            spellCheck={false}
            autoComplete="off"
            maxLength={33}
            value={command}
            onChange={(e) => {
              setCommand(e.target.value)
              setIssue('')
            }}
          />
        </label>
      )}
      {issue && (
        <p role="alert" className={ui.error}>
          {issue}
        </p>
      )}
      <button type="submit" className={ui.primary}>
        {t('Создать черновик', 'Create draft')}
      </button>
    </form>
  )
}
