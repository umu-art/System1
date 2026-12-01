import { useQueryClient } from '@tanstack/react-query'
import {
  Bot,
  Boxes,
  ChevronDown,
  MessageSquare,
  Moon,
  Radio,
  RefreshCw,
  Sun,
  UserCheck,
  Users,
} from 'lucide-react'
import { motion } from 'motion/react'
import { useEffect, useRef, type ReactNode } from 'react'
import { DebugLogDrawer } from '@/components/s1/DebugLogDrawer'
import { System1Logo } from '@/components/s1/System1Logo'
import { useAppState, type NavTab } from '@/lib/app-state'
import { useTheme } from '@/lib/theme'
import { cn } from '@/lib/utils'

interface NavItem {
  id: NavTab
  label: string
  icon: ReactNode
}

const PLATFORM_NAV: NavItem[] = [
  { id: 'owners', label: 'Владельцы', icon: <Users className="h-4 w-4" /> },
  { id: 'services', label: 'Сервисы', icon: <Boxes className="h-4 w-4" /> },
]

const SERVICE_NAV: NavItem[] = [
  { id: 'channels', label: 'Каналы', icon: <Radio className="h-4 w-4" /> },
  { id: 'clients', label: 'Клиенты', icon: <UserCheck className="h-4 w-4" /> },
  { id: 'dialogs', label: 'Диалоги', icon: <MessageSquare className="h-4 w-4" /> },
  { id: 'copilot', label: 'Копилот', icon: <Bot className="h-4 w-4" /> },
]

const ALL_NAV = [...PLATFORM_NAV, ...SERVICE_NAV]

export function AppShell({ children }: { children: ReactNode }) {
  const {
    activeTab,
    setActiveTab,
    services,
    servicesLoading,
    activeServiceId,
    activeService,
    setActiveServiceId,
  } = useAppState()
  const { theme, toggleTheme } = useTheme()
  const queryClient = useQueryClient()
  const mainRef = useRef<HTMLElement>(null)

  useEffect(() => {
    mainRef.current?.scrollTo({ top: 0 })
  }, [activeTab])

  const currentNav = ALL_NAV.find((n) => n.id === activeTab)
  const isServiceScoped = SERVICE_NAV.some((n) => n.id === activeTab)

  const renderNavButton = (item: NavItem) => {
    const active = activeTab === item.id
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
            className="absolute inset-0 rounded-lg bg-inverted"
          />
        )}
        <span className="relative z-10 flex flex-1 items-center gap-2.5 min-w-0">
          {item.icon}
          <span className="truncate">{item.label}</span>
        </span>
      </button>
    )
  }

  return (
    <div className="flex h-screen w-screen overflow-hidden bg-background text-foreground">
      {/* Sidebar — Variant A: Platform above, Active Service context below */}
      <aside className="flex w-60 shrink-0 flex-col border-r border-border bg-sidebar">
        <div className="flex h-14 items-center px-5">
          <System1Logo height={24} />
        </div>

        <nav className="flex-1 overflow-y-auto px-3 py-3">
          {/* Level 1: Platform */}
          <div className="space-y-0.5">
            <div className="px-3 pb-1.5 font-mono text-[10px] font-medium uppercase tracking-wider text-muted">
              Платформа
            </div>
            {PLATFORM_NAV.map(renderNavButton)}
          </div>

          <div className="my-4 border-t border-border" />

          {/* Level 2: Active Service */}
          <div className="space-y-2">
            <div className="px-3 font-mono text-[10px] font-medium uppercase tracking-wider text-muted">
              Сервис
            </div>

            <div className="relative px-1">
              <select
                value={activeServiceId}
                disabled={servicesLoading || services.length === 0}
                onChange={(e) => setActiveServiceId(e.target.value)}
                className="h-9 w-full appearance-none [-webkit-appearance:none] rounded-lg border border-border-strong bg-surface pl-3 pr-8 text-xs font-medium text-foreground transition-colors hover:border-foreground/40 focus:outline-none disabled:opacity-50 cursor-pointer"
              >
                {servicesLoading && <option value="">Загрузка…</option>}
                {!servicesLoading && services.length === 0 && (
                  <option value="">Нет сервисов</option>
                )}
                {services.map((svc) => (
                  <option key={svc.id} value={svc.id}>
                    {svc.name}
                  </option>
                ))}
              </select>
              <ChevronDown className="pointer-events-none absolute right-3.5 top-2.5 h-4 w-4 text-muted" />
            </div>

            <div className="ml-2.5 space-y-0.5 border-l border-border pl-2">
              {SERVICE_NAV.map(renderNavButton)}
            </div>
          </div>
        </nav>

        <div className="border-t border-border px-5 py-3 font-mono text-[11px] text-muted">
          stage.system1.pro
        </div>
      </aside>

      {/* Main area */}
      <div className="flex min-w-0 flex-1 flex-col">
        <header className="flex h-14 shrink-0 items-center justify-between gap-4 border-b border-border bg-sidebar/80 px-6 backdrop-blur-md">
          <div className="flex items-center gap-2.5 min-w-0">
            <h1 className="text-sm font-semibold tracking-tight text-foreground">
              {currentNav?.label}
            </h1>
            {isServiceScoped && activeService && (
              <>
                <span className="text-muted">/</span>
                <span className="truncate text-xs text-secondary">{activeService.name}</span>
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
              <RefreshCw className="h-3.5 w-3.5" />
            </button>

            <button
              type="button"
              onClick={toggleTheme}
              title={`Переключить на ${theme === 'dark' ? 'светлую' : 'тёмную'} тему`}
              className="inline-flex h-8 w-8 items-center justify-center rounded-lg border border-border bg-surface text-secondary transition-colors hover:border-border-strong hover:text-foreground cursor-pointer"
            >
              {theme === 'dark' ? <Sun className="h-4 w-4" /> : <Moon className="h-4 w-4" />}
            </button>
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
