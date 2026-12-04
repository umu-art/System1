import { useIsFetching, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  Blocks,
  Bot,
  Boxes,
  Check,
  ChevronsUpDown,
  GitBranch,
  MessageSquare,
  Moon,
  Radio,
  RefreshCw,
  Search,
  Sun,
  UserCheck,
  Users,
} from 'lucide-react'
import { motion } from 'motion/react'
import { Popover } from 'radix-ui'
import { useEffect, useRef, useState, type CSSProperties, type ReactNode } from 'react'
import { ProfileMenu } from '@/components/layout/ProfileMenu'
import { DebugLogDrawer } from '@/components/s1/DebugLogDrawer'
import { System1Logo } from '@/components/s1/System1Logo'
import { StatusDot } from '@/components/ui'
import { usesLocalCopilotProxy, workflowBlocksApi } from '@/lib/api'
import { useAppState, type NavTab } from '@/lib/app-state'
import { useDebugLog } from '@/lib/debug-log'
import { queryKeys } from '@/lib/query-keys'
import { useTheme } from '@/lib/theme'
import { cn } from '@/lib/utils'

interface NavItem {
  id: NavTab
  label: string
  icon: ReactNode
  accentVar: string
  dotClass: string
}

const PLATFORM_NAV: NavItem[] = [
  {
    id: 'owners',
    label: 'Владельцы',
    icon: <Users className="h-4 w-4" />,
    accentVar: 'var(--domain-platform)',
    dotClass: 'bg-domain-platform',
  },
  {
    id: 'services',
    label: 'Сервисы',
    icon: <Boxes className="h-4 w-4" />,
    accentVar: 'var(--domain-ui)',
    dotClass: 'bg-domain-ui',
  },
  {
    id: 'blocks',
    label: 'Каталог блоков',
    icon: <Blocks className="h-4 w-4" />,
    accentVar: 'var(--domain-scenario)',
    dotClass: 'bg-domain-scenario',
  },
]

const SERVICE_NAV: NavItem[] = [
  {
    id: 'channels',
    label: 'Каналы',
    icon: <Radio className="h-4 w-4" />,
    accentVar: 'var(--domain-analytics)',
    dotClass: 'bg-domain-analytics',
  },
  {
    id: 'clients',
    label: 'Клиенты',
    icon: <UserCheck className="h-4 w-4" />,
    accentVar: 'var(--domain-platform)',
    dotClass: 'bg-domain-platform',
  },
  {
    id: 'dialogs',
    label: 'Диалоги',
    icon: <MessageSquare className="h-4 w-4" />,
    accentVar: 'var(--domain-scenario)',
    dotClass: 'bg-domain-scenario',
  },
  {
    id: 'scenarios',
    label: 'Сценарии',
    icon: <GitBranch className="h-4 w-4" />,
    accentVar: 'var(--domain-scenario)',
    dotClass: 'bg-domain-scenario',
  },
  {
    id: 'copilot',
    label: 'Копилот',
    icon: <Bot className="h-4 w-4" />,
    accentVar: 'var(--domain-copilot)',
    dotClass: 'bg-domain-copilot',
  },
]

const ALL_NAV = [...PLATFORM_NAV, ...SERVICE_NAV]

type AppEnv = 'prod' | 'stage' | 'local'

function detectAppEnv(): { env: AppEnv; label: string; host: string } {
  const hostname = window.location.hostname.toLowerCase()
  if (usesLocalCopilotProxy || hostname === 'localhost' || hostname === '127.0.0.1' || hostname === '::1') {
    return { env: 'local', label: 'LOCAL', host: window.location.host || hostname }
  }
  if (hostname === 'stage.system1.pro' || hostname.startsWith('stage.')) {
    return { env: 'stage', label: 'STAGE', host: hostname }
  }
  return { env: 'prod', label: 'PROD', host: hostname || 'system1.pro' }
}

export function AppShell({ children }: { children: ReactNode }) {
  const appEnv = detectAppEnv()
  const {
    activeTab,
    setActiveTab,
    services,
    servicesLoading,
    ownersTotal,
    activeServiceId,
    activeService,
    setActiveServiceId,
    openService,
  } = useAppState()
  const { logs } = useDebugLog()
  const { theme, toggleTheme } = useTheme()
  const queryClient = useQueryClient()
  const isFetching = useIsFetching()
  const mainRef = useRef<HTMLElement>(null)

  const manifestQuery = useQuery({
    enabled: !(usesLocalCopilotProxy && activeTab === 'copilot'),
    queryKey: queryKeys.blockManifest(),
    queryFn: () => workflowBlocksApi.getWorkflowManifest(),
    staleTime: 300_000,
    retry: false,
  })

  const [switcherOpen, setSwitcherOpen] = useState(false)
  const [svcSearch, setSvcSearch] = useState('')

  useEffect(() => {
    mainRef.current?.scrollTo({ top: 0 })
  }, [activeTab])

  const currentNav = ALL_NAV.find((n) => n.id === activeTab) ?? PLATFORM_NAV[0]
  const isServiceScoped = SERVICE_NAV.some((n) => n.id === activeTab)
  const latestLog = logs[0]

  const filteredServices = services.filter((svc) => {
    const q = svcSearch.trim().toLowerCase()
    if (!q) return true
    return svc.name.toLowerCase().includes(q) || svc.id.toLowerCase().includes(q)
  })

  const blockTypesCount = manifestQuery.data?.blockTypes.length
  const navCounts: Partial<Record<NavTab, number>> = {
    owners: ownersTotal,
    services: services.length > 0 ? services.length : undefined,
    blocks: blockTypesCount && blockTypesCount > 0 ? blockTypesCount : undefined,
  }

  const renderNavButton = (item: NavItem) => {
    const active = activeTab === item.id
    const count = navCounts[item.id]
    return (
      <button
        key={item.id}
        type="button"
        onClick={() => setActiveTab(item.id)}
        className={cn(
          'relative flex w-full items-center gap-2.5 rounded-lg px-3 py-2 text-left text-[13px] font-medium transition-colors cursor-pointer',
          active ? 'text-inverted-foreground' : 'text-secondary hover:text-foreground',
        )}
      >
        {active && (
          <motion.span
            layoutId="sidebar-pill"
            transition={{ type: 'spring', stiffness: 480, damping: 36 }}
            className="bezel-primary absolute inset-0 rounded-lg bg-inverted"
          />
        )}
        <span className="relative z-10 flex min-w-0 flex-1 items-center gap-2.5">
          {item.icon}
          <span className="truncate">{item.label}</span>
        </span>
        {count !== undefined && (
          <span
            className={cn(
              'relative z-10 rounded px-1.5 py-0.5 font-mono text-[10px] tabular-nums',
              active ? 'bg-inverted-foreground/15 text-inverted-foreground' : 'bg-elevated text-muted',
            )}
          >
            {count}
          </span>
        )}
      </button>
    )
  }

  return (
    <div
      style={{ '--active-accent': currentNav.accentVar } as CSSProperties}
      className="flex h-screen w-screen overflow-hidden bg-background text-foreground"
    >
      <aside className="flex w-[252px] shrink-0 flex-col border-r border-border bg-sidebar">
        <div className="flex h-14 items-center justify-between gap-2 px-4">
          <System1Logo height={22} />
          <span
            className={cn(
              'rounded-md border px-1.5 py-0.5 font-mono text-[10px] font-medium tracking-wider',
              appEnv.env === 'prod'
                ? 'border-domain-analytics/30 bg-domain-analytics/10 text-domain-analytics'
                : 'border-border-strong bg-elevated text-muted',
            )}
          >
            {appEnv.label}
          </span>
        </div>

        <nav className="flex-1 overflow-y-auto px-3 py-2">
          <div className="space-y-0.5">
            <div className="px-3 pb-1.5 font-mono text-[10px] font-medium uppercase tracking-wider text-muted">
              Платформа
            </div>
            {PLATFORM_NAV.map(renderNavButton)}
          </div>

          <div className="my-4 border-t border-border" />

          <div className="space-y-2">
            <div className="flex items-center justify-between px-3">
              <span className="font-mono text-[10px] font-medium uppercase tracking-wider text-muted">
                Контекст сервиса
              </span>
            </div>

            <Popover.Root
              open={switcherOpen}
              onOpenChange={(o) => {
                setSwitcherOpen(o)
                if (!o) setSvcSearch('')
              }}
            >
              <Popover.Trigger asChild>
                <button
                  type="button"
                  disabled={servicesLoading && services.length === 0}
                  className="surface-card flex h-9 w-full items-center justify-between gap-2 rounded-lg px-2.5 text-left text-xs font-medium text-foreground transition-colors hover:border-border-strong disabled:opacity-50 cursor-pointer"
                >
                  <span className="flex min-w-0 items-center gap-2">
                    <StatusDot tone={activeService ? 'analytics' : 'muted'} />
                    <span className="truncate">
                      {servicesLoading && services.length === 0
                        ? 'Загрузка…'
                        : activeService?.name ?? 'Нет сервисов'}
                    </span>
                  </span>
                  <ChevronsUpDown className="h-3.5 w-3.5 shrink-0 text-muted" />
                </button>
              </Popover.Trigger>
              <Popover.Portal>
                <Popover.Content
                  align="start"
                  sideOffset={6}
                  className="z-50 w-64 rounded-xl border border-border-strong bg-surface p-1.5 shadow-2xl animate-in fade-in-0 zoom-in-95 duration-100"
                >
                  <div className="relative mb-1.5">
                    <Search className="pointer-events-none absolute left-2.5 top-2 h-3.5 w-3.5 text-muted" />
                    <input
                      autoFocus
                      value={svcSearch}
                      onChange={(e) => setSvcSearch(e.target.value)}
                      placeholder="Найти сервис…"
                      className="h-7 w-full rounded-lg border border-border bg-subtle pl-8 pr-2.5 text-xs text-foreground placeholder:text-muted/70 focus:border-border-strong focus:outline-none"
                    />
                  </div>
                  <div className="max-h-56 space-y-0.5 overflow-y-auto">
                    {filteredServices.length === 0 ? (
                      <div className="px-2.5 py-3 text-center text-[11px] text-muted">
                        Сервисы не найдены
                      </div>
                    ) : (
                      filteredServices.map((svc) => {
                        const selected = svc.id === activeServiceId
                        return (
                          <button
                            key={svc.id}
                            type="button"
                            onClick={() => {
                              setActiveServiceId(svc.id)
                              setSwitcherOpen(false)
                            }}
                            className={cn(
                              'flex w-full items-center justify-between gap-2 rounded-lg px-2.5 py-1.5 text-left text-xs transition-colors cursor-pointer',
                              selected
                                ? 'bg-elevated font-medium text-foreground'
                                : 'text-secondary hover:bg-subtle hover:text-foreground',
                            )}
                          >
                            <span className="flex min-w-0 items-center gap-2">
                              <StatusDot tone={selected ? 'analytics' : 'muted'} />
                              <span className="truncate">{svc.name}</span>
                            </span>
                            {selected && <Check className="h-3.5 w-3.5 shrink-0" />}
                          </button>
                        )
                      })
                    )}
                  </div>
                  <div className="mt-1.5 border-t border-border pt-1.5">
                    <button
                      type="button"
                      onClick={() => {
                        setSwitcherOpen(false)
                        setActiveTab('services')
                      }}
                      className="flex w-full items-center gap-2 rounded-lg px-2.5 py-1.5 text-left text-[11px] text-muted transition-colors hover:bg-subtle hover:text-foreground cursor-pointer"
                    >
                      <Boxes className="h-3.5 w-3.5" />
                      Все сервисы ({services.length})
                    </button>
                  </div>
                </Popover.Content>
              </Popover.Portal>
            </Popover.Root>

            <div className="ml-2 space-y-0.5 border-l border-border pl-2">
              {SERVICE_NAV.map(renderNavButton)}
            </div>
          </div>
        </nav>

        <div className="flex items-center justify-between gap-2 border-t border-border px-4 py-2.5 font-mono text-[11px] text-muted">
          <div className="flex min-w-0 items-center gap-2">
            <StatusDot
              tone={latestLog && !latestLog.ok ? 'danger' : 'analytics'}
              pulse={!latestLog || latestLog.ok}
            />
            <span className="truncate">{appEnv.host}</span>
          </div>
          {latestLog && (
            <span className="shrink-0 tabular-nums text-[10px]">{latestLog.latencyMs}ms</span>
          )}
        </div>
      </aside>

      <div className="flex min-w-0 flex-1 flex-col">
        <header className="ambient-glow flex h-14 shrink-0 items-center justify-between gap-4 border-b border-border bg-sidebar/85 px-6 backdrop-blur-md">
          <div className="flex min-w-0 items-center gap-2.5">
            <span className={cn('h-2 w-2 shrink-0 rounded-full', currentNav.dotClass)} />
            <h1 className="text-sm font-semibold tracking-tight text-foreground">
              {currentNav.label}
            </h1>
            {isServiceScoped && activeService && (
              <>
                <span className="text-muted">/</span>
                <button
                  type="button"
                  onClick={() => openService(activeService.id)}
                  title="Открыть инспектор сервиса"
                  className="inline-flex min-w-0 items-center gap-1.5 rounded-md border border-border bg-surface px-2 py-0.5 text-xs font-medium text-secondary transition-colors hover:border-border-strong hover:text-foreground cursor-pointer"
                >
                  <span className="truncate">{activeService.name}</span>
                </button>
              </>
            )}
          </div>

          <div className="flex items-center gap-2">
            <button
              type="button"
              onClick={() => void queryClient.invalidateQueries()}
              title="Обновить данные"
              className="inline-flex h-8 w-8 items-center justify-center rounded-lg border border-border bg-surface text-secondary transition-colors hover:border-border-strong hover:text-foreground cursor-pointer"
            >
              <RefreshCw className={cn('h-3.5 w-3.5', isFetching > 0 && 'animate-spin')} />
            </button>

            <button
              type="button"
              onClick={toggleTheme}
              title={`Переключить на ${theme === 'dark' ? 'светлую' : 'тёмную'} тему`}
              className="inline-flex h-8 w-8 items-center justify-center rounded-lg border border-border bg-surface text-secondary transition-colors hover:border-border-strong hover:text-foreground cursor-pointer"
            >
              {theme === 'dark' ? <Sun className="h-4 w-4" /> : <Moon className="h-4 w-4" />}
            </button>

            <ProfileMenu />
          </div>
        </header>

        <main ref={mainRef} className="min-h-0 flex-1 overflow-y-auto [scrollbar-gutter:stable]">
          {children}
        </main>

        <DebugLogDrawer />
      </div>
    </div>
  )
}
