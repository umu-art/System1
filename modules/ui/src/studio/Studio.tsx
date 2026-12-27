import { useConfirm } from './Confirm'
import { skipToken, useQuery, useQueryClient, type QueryClient } from '@tanstack/react-query'
import { Popover } from 'radix-ui'
import {
  lazy,
  Suspense,
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
  useSyncExternalStore,
} from 'react'
import { type OwnerDto, ResponseError, type ServiceDto } from 's1-ui-api'
import { navigate } from '@/lib/router'
import { PickerLoading, SectionLoading } from './StudioLoading'
import { StudioLink } from './StudioLink'
import { readRoute, sections, studioPath, type Destination } from './routes'
import { useSignOut } from '@/features/auth/useSignOut'
import { useMe } from '@/lib/auth'
import { Notifications } from './Notifications'
import { nextPage, servicesApi, workflowsApi } from './api'
import { initials } from './Avatar'
import { ServicePicker } from './ServicePicker'
import { Icon } from './Icon'
import { useLocale } from './locale'
import { DraftProvider, useDrafts } from './dialogs/drafts'
import { Dialogs } from './dialogs/Dialogs'
import s from './Studio.module.css'

const Audience = lazy(() => import('./audience/Audience').then((m) => ({ default: m.Audience })))
const Scenarios = lazy(() =>
  import('./scenarios/Scenarios').then((m) => ({ default: m.Scenarios })),
)
const Settings = lazy(() => import('./settings/Settings').then((m) => ({ default: m.Settings })))

const icons = {
  dialogs: 'chat',
  audience: 'users',
  scenarios: 'workflow',
  settings: 'settings',
} as const
const serviceKey = 's1-ui-service'

async function accessibleServices(ownerId: string, signal: AbortSignal) {
  const items: ServiceDto[] = []
  let page: number | undefined = 0
  do {
    const response = await servicesApi.listServices({ ownerId, page, size: 100 }, { signal })
    items.push(...response.items.filter((item) => item.ownerId === ownerId))
    page = nextPage(response)
  } while (page !== undefined)
  return items
}

async function workflowService(userId: string, workflowId: string, signal: AbortSignal) {
  try {
    const workflow = await workflowsApi.getWorkflow({ userId, workflowId }, { signal })
    return workflow.workflowId === workflowId ? workflow.serviceId : null
  } catch (error) {
    if (error instanceof ResponseError && [403, 404].includes(error.response.status)) return null
    throw error
  }
}

function hasPendingChanges(cache: QueryClient, ownerId: string) {
  return cache
    .getQueriesData({ queryKey: ['studio', ownerId] })
    .some(
      ([key, data]) =>
        (key[3] === 'publishing' && data === true) ||
        (key[3] === 'unapplied' && data instanceof Map && data.size > 0) ||
        (key[3] === 'local-edits' &&
          data instanceof Map &&
          [...data.values()].some((v) => v.status !== 'device')),
    )
}

function Profile({ owner, onLegacy }: { owner: OwnerDto; onLegacy: () => void }) {
  const cache = useQueryClient()
  const { locale, setLocale, t } = useLocale()
  const [busy, setBusy] = useState(false)
  const { drafts, allowUnload } = useDrafts()
  const signOut = useSignOut()
  const sending = Object.values(drafts).some((draft) => draft.sending)
  const [ask, confirmation] = useConfirm()
  const allowNavigation = useRef(false)
  useEffect(() => {
    function guard(event: BeforeUnloadEvent) {
      if (allowNavigation.current || !hasPendingChanges(cache, owner.id)) return
      event.preventDefault()
      event.returnValue = true
    }
    window.addEventListener('beforeunload', guard)
    return () => window.removeEventListener('beforeunload', guard)
  }, [cache, owner.id])
  function leave(proceed: () => void) {
    const edits = hasPendingChanges(cache, owner.id)
    const replies = Object.keys(drafts).length > 0
    if (!edits && !replies) return proceed()
    ask({
      title: t('Выйти без сохранения?', 'Leave without saving?'),
      description: [
        edits &&
          t(
            'Несохранённые правки сценариев будут потеряны.',
            'Unsaved workflow edits will be lost.',
          ),
        replies &&
          t(
            'Неотправленные ответы и вложения будут потеряны.',
            'Unsent replies and attachments will be lost.',
          ),
      ]
        .filter(Boolean)
        .join(' '),
      action: t('Продолжить', 'Continue'),
      proceed,
    })
  }
  const name = [owner.firstName, owner.lastName].join(' ')
  return (
    <Popover.Root>
      {confirmation}
      <Popover.Trigger className={s.account} aria-label={t('Профиль', 'Profile')} title={name}>
        <span className={s.avatar}>{initials(name)}</span>
        <span className={s.identity}>
          <span className={s.cut}>{name}</span>
          <small className={s.cut}>{owner.email}</small>
        </span>
        <Icon name="more" size={16} />
      </Popover.Trigger>
      <Popover.Content
        side="top"
        align="start"
        className={`${s.popup} ${s.profile}`}
        sideOffset={6}
        collisionPadding={10}
      >
        <p>{t('Язык интерфейса', 'Language')}</p>
        {(['ru', 'en'] as const).map((value) => (
          <button key={value} aria-pressed={locale === value} onClick={() => setLocale(value)}>
            <span lang={value}>{value === 'ru' ? 'Русский' : 'English'}</span>
            {locale === value && <Icon name="check" size={16} />}
          </button>
        ))}
        <hr />
        {sending && (
          <p role="status">
            {t('Дождитесь отправки сообщения', 'Please wait for the message to be sent')}
          </p>
        )}
        <button
          disabled={sending || busy}
          onClick={() => {
            leave(onLegacy)
          }}
        >
          <Icon name="side" size={17} />
          {t('Вернуться в прежний интерфейс', 'Switch to the previous interface')}
        </button>
        <button
          disabled={busy || sending}
          onClick={() =>
            leave(async () => {
              setBusy(true)
              await signOut(() => {
                allowNavigation.current = true
                allowUnload()
              })
              setBusy(false)
            })
          }
        >
          <Icon name="back" size={17} />
          {t('Выйти', 'Sign out')}
        </button>
      </Popover.Content>
    </Popover.Root>
  )
}

type StudioProps = { onLegacy: () => void; path: string }
export default function Studio({ onLegacy, path }: StudioProps) {
  const { data: me } = useMe()
  if (!me) return null
  return (
    <DraftProvider>
      <Workspace owner={me} path={path} onLegacy={onLegacy} />
    </DraftProvider>
  )
}

const autoCompact = window.matchMedia('(max-width: 1239px)')
function subscribeWidth(onChange: () => void) {
  autoCompact.addEventListener('change', onChange)
  return () => autoCompact.removeEventListener('change', onChange)
}

function Workspace({ owner, onLegacy, path }: StudioProps & { owner: OwnerDto }) {
  const { t } = useLocale()
  const [lastService, setLastService] = useState(() => {
    try {
      return localStorage.getItem(serviceKey)
    } catch {
      return null
    }
  })
  const route = readRoute(path)
  const section = route?.section ?? 'dialogs'
  const [open, setOpen] = useState(false)
  const [compactChoice, setCompact] = useState<boolean>()
  const compactDefault = useSyncExternalStore(subscribeWidth, () => autoCompact.matches)
  const compact = compactChoice ?? compactDefault
  const services = useQuery({
    queryKey: ['studio', 'services', owner.id],
    queryFn: ({ signal }) => accessibleServices(owner.id, signal),
  })
  const directId = route?.section === 'scenarios' && !route.serviceId ? route.workflowId : undefined
  const lookup = useQuery({
    queryKey: ['studio', owner.id, 'workflow-service', directId],
    queryFn: directId ? ({ signal }) => workflowService(owner.id, directId, signal) : skipToken,
    gcTime: 0,
  })
  const preferred = services.data?.find((item) => item.id === lastService) ?? services.data?.[0]
  const serviceId = directId ? lookup.data : route?.serviceId
  const active =
    directId || serviceId ? services.data?.find((item) => item.id === serviceId) : preferred
  const targetService = active ?? preferred
  const unavailable = !route || (!!(directId || serviceId) && !active)
  const failure = services.isError ? services : directId && lookup.isError ? lookup : null
  const canonical = active && route ? studioPath(active.id, route) : null
  useLayoutEffect(() => {
    if (canonical && canonical !== path) navigate(canonical, { replace: true })
  }, [canonical, path])
  const labels = {
    dialogs: t('Диалоги', 'Dialogs'),
    audience: t('Аудитория', 'Audience'),
    scenarios: t('Сценарии', 'Workflows'),
    settings: t('Настройки', 'Settings'),
  }
  const title = active && !unavailable ? labels[section] + ' · ' + active.name : labels[section]
  useEffect(() => {
    document.title = title + ' · System1'
    return () => {
      document.title = 'System1'
    }
  }, [title])
  useEffect(() => {
    if (!active) return
    setLastService(active.id)
    try {
      localStorage.setItem(serviceKey, active.id)
    } catch {
      /* Selection still works in memory. */
    }
  }, [active?.id])
  useEffect(() => {
    if (!open) return
    const close = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && !e.defaultPrevented) setOpen(false)
    }
    window.addEventListener('keydown', close)
    return () => window.removeEventListener('keydown', close)
  }, [open])
  function go(serviceId: string, destination: Destination, replace = false) {
    setOpen(false)
    navigate(studioPath(serviceId, destination), { replace })
  }
  const onMenu = () => setOpen(true)
  const toggle = compact
    ? t('Развернуть меню', 'Expand sidebar')
    : t('Свернуть меню', 'Collapse sidebar')
  const close = t('Закрыть меню', 'Close menu')
  const resolvingService = services.isPending || (directId && lookup.isPending)
  const loading = <SectionLoading route={route} onMenu={onMenu} />
  return (
    <div className={s.studio} data-studio="" data-compact={compact} data-menu={open}>
      {open && <button className={s.scrim} aria-label={close} onClick={() => setOpen(false)} />}
      <nav aria-label={t('Навигация', 'Navigation')} className={s.rail}>
        <div className={s.brand}>
          <span>
            <img alt="System1" height="25" src="/system1-logo.png" />
          </span>
          <button
            aria-label={toggle}
            title={toggle}
            aria-expanded={!compact}
            onClick={() => setCompact(!compact)}
          >
            <Icon name="side" size={18} />
          </button>
          <button aria-label={close} onClick={() => setOpen(false)}>
            <Icon name="x" size={18} />
          </button>
        </div>
        {resolvingService ? (
          <PickerLoading />
        ) : (
          <ServicePicker
            active={active}
            services={services.data ?? []}
            ownerId={owner.id}
            select={(service) => {
              if (service.id !== active?.id || unavailable) {
                go(service.id, { section })
              }
              setOpen(false)
            }}
          />
        )}
        {sections.map((page) => {
          const icon = icons[page]
          return (
            <StudioLink
              key={page}
              serviceId={targetService?.id ?? ''}
              route={{ section: page }}
              aria-current={!unavailable && page === section ? 'page' : undefined}
              className={s.item}
              data-last={page === 'settings'}
              title={labels[page]}
              aria-label={labels[page]}
              onFollow={() => {
                if (targetService) go(targetService.id, { section: page })
                else setOpen(false)
              }}
            >
              <Icon name={icon} size={19} />
              <span>{labels[page]}</span>
            </StudioLink>
          )
        })}
        <Profile owner={owner} onLegacy={onLegacy} />
      </nav>
      <main className={s.main} key={active?.id}>
        {resolvingService ? (
          loading
        ) : failure || !active || !route ? (
          <div className={s.center}>
            <button className={s.mobile} onClick={onMenu}>
              <Icon name="menu" size={18} />
              {t('Меню', 'Menu')}
            </button>
            {failure ? (
              <>
                <p role="alert">
                  {services.isError
                    ? t('Не удалось загрузить сервисы', 'Could not load services')
                    : t('Не удалось загрузить сценарий', 'Could not load workflow')}
                </p>
                <button className={s.primary} onClick={() => void failure.refetch()}>
                  {t('Повторить', 'Retry')}
                </button>
              </>
            ) : unavailable ? (
              <>
                <p role="alert">
                  {directId
                    ? t(
                        'Сценарий недоступен или у вас нет доступа',
                        'This workflow is unavailable or you don’t have access',
                      )
                    : route
                      ? t(
                          'Сервис недоступен или у вас нет доступа',
                          'This service is unavailable or you don’t have access',
                        )
                      : t('Не удалось открыть ссылку', 'Could not open this link')}
                </p>
                <button className={s.primary} onClick={() => navigate('/app', { replace: true })}>
                  {t('Перейти в System1', 'Go to System1')}
                </button>
              </>
            ) : (
              <>
                <h1>{t('Создайте первый сервис', 'Create your first service')}</h1>
                <ServicePicker
                  createOnly
                  services={[]}
                  ownerId={owner.id}
                  select={(service) => go(service.id, { section: 'settings' })}
                />
              </>
            )}
          </div>
        ) : (
          <Suspense fallback={loading}>
            {route.section === 'dialogs' && (
              <Dialogs serviceId={active.id} route={route} onMenu={onMenu} />
            )}
            {route.section === 'audience' && <Audience serviceId={active.id} onMenu={onMenu} />}
            {route.section === 'scenarios' && (
              <Scenarios
                serviceId={active.id}
                ownerId={active.ownerId}
                workflowId={route.workflowId}
                onSelect={(workflowId, replace) =>
                  go(active.id, { section: 'scenarios', workflowId }, replace)
                }
                onMenu={onMenu}
              />
            )}
            {route.section === 'settings' && (
              <Settings
                serviceName={active.name}
                serviceId={active.id}
                section={route.tab ?? 'channels'}
                onMenu={onMenu}
              />
            )}
          </Suspense>
        )}
      </main>
      <Notifications />
    </div>
  )
}
