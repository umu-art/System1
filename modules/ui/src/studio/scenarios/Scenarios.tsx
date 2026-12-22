import { skipToken, useQueries, useQuery, useQueryClient } from '@tanstack/react-query'
import { DropdownMenu } from 'radix-ui'
import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react'
import type { WorkflowBlockDto } from 's1-ui-api'
import { workflowsApi, workflowBlocksApi } from '@/studio/api'
import { useLocale, type Locale } from '@/studio/locale'
import { Icon } from '../Icon'
import { Skeleton } from '../Skeleton'
import { StudioLink } from '../StudioLink'
import { Graph } from './Graph'
import {
  GraphLoading,
  LibraryControls,
  RowLoading,
  ScenarioHeading,
  ScenariosLoading,
  TabLoading,
} from './ScenariosLoading'
import { readGraph } from './workflow'
import css from './Scenarios.module.css'

type Props = {
  ownerId: string
  serviceId: string
  workflowId?: string
  onSelect: (id?: string, replace?: boolean) => void
  onMenu: () => void
}
type Tab = { id: string; title: string; subtitle: string; trigger: string; pending: boolean }

const russianPlural = new Intl.PluralRules('ru')

function blockCount(count: number, locale: Locale) {
  if (locale === 'en') return count + (count === 1 ? ' block' : ' blocks')
  const plural = russianPlural.select(count)
  return count + (plural === 'one' ? ' блок' : plural === 'few' ? ' блока' : ' блоков')
}

function ScenarioTabs({
  serviceId,
  tabs,
  rows,
  current,
  open,
  close,
  back,
}: {
  serviceId: string
  tabs: Tab[]
  rows: Tab[]
  current: string
  open: (id: string) => void
  close: (id: string) => void
  back: () => void
}) {
  const { t } = useLocale()
  const strip = useRef<HTMLDivElement>(null)
  const selected = useRef<HTMLDivElement>(null)
  const all = t('Все сценарии', 'All workflows')
  const more = t('Открыть ещё один сценарий', 'Open another workflow')
  const heading = t('Сценарии', 'Workflows')

  useLayoutEffect(() => {
    const container = strip.current
    const tab = selected.current
    if (!container || !tab) return
    const align = () => {
      const left = tab.offsetLeft
      const right = left + tab.offsetWidth
      if (right > container.scrollLeft + container.clientWidth)
        container.scrollLeft = right - container.clientWidth
      if (left < container.scrollLeft) container.scrollLeft = left
    }
    if (document.activeElement === document.body)
      tab.querySelector('a')?.focus({ preventScroll: true })
    align()
    const observer = new ResizeObserver(align)
    observer.observe(container)
    for (const child of container.children) observer.observe(child)
    return () => observer.disconnect()
  }, [current, tabs.length])

  useEffect(() => {
    const el = strip.current
    if (!el) return
    function scroll(event: WheelEvent) {
      if (
        !el ||
        event.ctrlKey ||
        event.metaKey ||
        Math.abs(event.deltaX) >= Math.abs(event.deltaY) ||
        el.scrollWidth <= el.clientWidth
      )
        return
      event.preventDefault()
      el.scrollLeft += event.deltaY
    }
    el.addEventListener('wheel', scroll, { passive: false })
    return () => el.removeEventListener('wheel', scroll)
  }, [])

  return (
    <div className={css.work}>
      <button className={css.icon} title={all} aria-label={all} onClick={back}>
        <Icon name="back" />
      </button>
      <div
        ref={strip}
        className={css.tabs}
        role="group"
        aria-label={t('Открытые сценарии', 'Open workflows')}
      >
        {tabs.map((tab) => {
          const active = tab.id === current
          const label = tab.pending
            ? t('Закрыть вкладку', 'Close tab')
            : t('Закрыть вкладку «' + tab.title + '»', 'Close tab “' + tab.title + '”')
          return (
            <div
              key={tab.id}
              className={css.tab}
              data-active={active}
              ref={active ? selected : null}
            >
              <StudioLink
                serviceId={serviceId}
                route={{ section: 'scenarios', workflowId: tab.id }}
                className={css.choose}
                title={
                  tab.pending
                    ? undefined
                    : [tab.title, tab.trigger, tab.subtitle].filter(Boolean).join(' · ')
                }
                aria-label={tab.pending ? t('Загрузка сценария', 'Loading workflow') : undefined}
                aria-current={active ? 'page' : 'false'}
                onFollow={() => open(tab.id)}
              >
                {tab.pending ? (
                  <TabLoading />
                ) : (
                  <>
                    <Icon name="workflow" size={17} />
                    <span className={css.cut}>{tab.title}</span>
                    <small className={css.cut}>{tab.subtitle}</small>
                  </>
                )}
              </StudioLink>
              <button
                className={css.icon}
                title={label}
                aria-label={label}
                onClick={() => close(tab.id)}
              >
                <Icon name="x" size={15} />
              </button>
            </div>
          )
        })}
      </div>
      <DropdownMenu.Root modal={false}>
        <DropdownMenu.Trigger className={css.icon} title={more} aria-label={more}>
          <Icon name="plus" />
        </DropdownMenu.Trigger>
        <DropdownMenu.Content
          className={css.popover}
          aria-label={heading}
          align="start"
          sideOffset={6}
          collisionPadding={10}
          loop
          onEscapeKeyDown={(event) => event.stopPropagation()}
          onKeyDown={(event) => {
            if (event.key !== 'Tab') return
            event.preventDefault()
            const items = [
              ...event.currentTarget.querySelectorAll<HTMLElement>('[role="menuitem"]'),
            ]
            const index = items.findIndex((item) => item === document.activeElement)
            const next = index < 0 ? (event.shiftKey ? -1 : 0) : index + (event.shiftKey ? -1 : 1)
            items.at(next % items.length)?.focus()
          }}
        >
          <DropdownMenu.Label className={css.popTitle}>{heading}</DropdownMenu.Label>
          {rows.map((row) =>
            row.pending ? (
              <div key={row.id} className={css.menuRow} aria-hidden="true">
                <Icon name="workflow" size={17} />
                <span>
                  <Skeleton width={86} height={12} />
                </span>
              </div>
            ) : (
              <DropdownMenu.Item
                key={row.id}
                className={css.menuRow}
                aria-current={current === row.id ? 'page' : undefined}
                textValue={row.title}
                onSelect={() => open(row.id)}
              >
                <Icon name="workflow" size={17} />
                <span>{row.title}</span>
                {row.id === current ? <Icon name="check" size={15} /> : <i />}
              </DropdownMenu.Item>
            ),
          )}
        </DropdownMenu.Content>
      </DropdownMenu.Root>
    </div>
  )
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
  const select = useCallback((blocks: WorkflowBlockDto[]) => readGraph(blocks, locale), [locale])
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
      select,
    })),
  })

  const failure = t('Не удалось загрузить сценарии', 'Couldn’t load workflows')
  const retry = t('Повторить', 'Retry')
  const error = t('Не удалось загрузить этапы', 'Couldn’t load steps')
  const corrupt = t('Не удалось прочитать граф', 'Couldn’t read graph')
  const rows = items.map(({ workflowId: id }, index) => {
    const query = graphs[index]
    const steps = query.data
    const blocks = steps ? [...steps.values()] : []
    const entries = blocks.filter((step) => step.entry)
    const command = entries.some((step) => step.type === 'command')
    const message = entries.some((step) => step.type === 'wait_message')
    // WorkflowDto exposes neither a display name nor a publication state.
    const title = entries.map((step) => step.entry).join(' · ') || t('Без названия', 'Untitled')
    const trigger =
      command && message
        ? t('Команда или сообщение', 'Command or message')
        : command
          ? t('Команда', 'Command')
          : message
            ? t('Сообщение', 'Message')
            : steps
              ? t('Нет точки входа', 'No entry point')
              : ''
    const subtitle = query.isError
      ? error
      : !steps
        ? corrupt
        : blocks.some((step) => step.invalid)
          ? t('Ошибка в графе', 'Graph error')
          : blockCount(steps.size, locale)
    return { id, title, subtitle, trigger, steps, query, pending: query.isPending }
  })
  const byId = new Map(rows.map((row) => [row.id, row]))
  const tabIds = useMemo(() => {
    if (!list.data) return opened
    const ids = new Set(list.data.map((item) => item.workflowId))
    const valid = opened.filter((id) => ids.has(id))
    if (current && ids.has(current) && !valid.includes(current)) return [...valid, current]
    return valid.length === opened.length ? opened : valid
  }, [list.data, opened, current])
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

  if (list.isPending || (current && !active && list.isFetching && !list.isError)) {
    return <ScenariosLoading editor={Boolean(current)} onMenu={onMenu} onBack={() => onSelect()} />
  }

  return (
    <section
      className={css.workspace}
      onKeyDown={(event) => {
        if (
          current &&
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
            back={() => onSelect()}
          />
        </header>
      ) : (
        <ScenarioHeading onMenu={onMenu} />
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
      {tabs.map(({ id, steps, query }) => (
        <div key={id} className={css.panel} hidden={id !== current}>
          {(query.isError || (!query.isPending && !steps)) && (
            <div className={css.notice} role="alert">
              {query.isError ? error : corrupt}{' '}
              <button onClick={() => void query.refetch()}>{retry}</button>
            </div>
          )}
          {query.isPending && <GraphLoading />}
          {steps &&
            (steps.size ? (
              <Graph steps={steps} />
            ) : (
              <p className={css.empty}>
                {t('В этом сценарии ещё нет этапов', 'This workflow has no steps yet')}
              </p>
            ))}
        </div>
      ))}
    </section>
  )
}
