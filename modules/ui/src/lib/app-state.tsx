import { useQuery } from '@tanstack/react-query'
import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useState,
  type ReactNode,
} from 'react'
import type { ServiceDto } from 's1-ui-api'
import { usesLocalCopilotProxy, ownersApi, servicesApi } from '@/lib/api'
import { restoreCopilotSessionOnce } from '@/lib/copilot-store'
import { queryKeys } from '@/lib/query-keys'

export type NavTab =
  | 'owners'
  | 'services'
  | 'blocks'
  | 'channels'
  | 'clients'
  | 'dialogs'
  | 'scenarios'
  | 'copilot'

const VALID_TABS: NavTab[] = [
  'owners',
  'services',
  'blocks',
  'channels',
  'clients',
  'dialogs',
  'scenarios',
  'copilot',
]
const TAB_STORAGE_KEY = 's1-ui-tab'
const SERVICE_STORAGE_KEY = 's1-ui-service'

function isNavTab(value: string | null | undefined): value is NavTab {
  return Boolean(value && VALID_TABS.includes(value as NavTab))
}

function getInitialTab(): NavTab {
  if (typeof window === 'undefined') return 'owners'
  const fromHash = window.location.hash.replace(/^#/, '')
  if (isNavTab(fromHash)) return fromHash
  const stored = window.localStorage.getItem(TAB_STORAGE_KEY)
  if (isNavTab(stored)) return stored
  return 'owners'
}

interface AppStateContextValue {
  activeTab: NavTab
  setActiveTab: (tab: NavTab) => void
  services: ServiceDto[]
  servicesLoading: boolean
  ownersTotal: number | undefined
  activeServiceId: string
  activeService: ServiceDto | undefined
  setActiveServiceId: (id: string) => void
  selectServiceAndGo: (serviceId: string, tab: NavTab) => void
  inspectServiceId: string | null
  clearInspectServiceId: () => void
  openService: (serviceId: string) => void
  focusedClientId: string | null
  clearFocusedClientId: () => void
  openClientDialogs: (clientId: string) => void
  focusedDialogId: string | null
  clearFocusedDialogId: () => void
  openDialogById: (dialogId: string, serviceId?: string) => void
  focusedWorkflowId: string | null
  clearFocusedWorkflowId: () => void
  openWorkflow: (workflowId: string, serviceId?: string) => void
  focusedRunId: string | null
  clearFocusedRunId: () => void
  openScenarioRun: (runId: string, opts?: { workflowId?: string; serviceId?: string }) => void
}

const AppStateContext = createContext<AppStateContextValue | null>(null)

export function AppStateProvider({ children }: { children: ReactNode }) {
  const [activeTab, setActiveTabState] = useState<NavTab>(getInitialTab)
  const [activeServiceId, setActiveServiceIdState] = useState<string>(() => {
    if (typeof window === 'undefined') return ''
    return window.localStorage.getItem(SERVICE_STORAGE_KEY) ?? ''
  })
  const [inspectServiceId, setInspectServiceId] = useState<string | null>(null)
  const [focusedClientId, setFocusedClientId] = useState<string | null>(null)
  const [focusedDialogId, setFocusedDialogId] = useState<string | null>(null)
  const [focusedWorkflowId, setFocusedWorkflowId] = useState<string | null>(null)
  const [focusedRunId, setFocusedRunId] = useState<string | null>(null)

  const needsPlatform = !(usesLocalCopilotProxy && activeTab === 'copilot')
  const servicesQuery = useQuery({
    enabled: needsPlatform,
    queryKey: queryKeys.services(),
    queryFn: () => servicesApi.listServices({ page: 0, size: 100 }),
  })

  const ownersQuery = useQuery({
    enabled: needsPlatform,
    queryKey: queryKeys.owners(),
    queryFn: () => ownersApi.listOwners({ page: 0, size: 100 }),
    staleTime: 30_000,
  })

  const services = servicesQuery.data?.items ?? []

  const setActiveTab = useCallback((tab: NavTab) => {
    setActiveTabState(tab)
    if (typeof window !== 'undefined') {
      window.localStorage.setItem(TAB_STORAGE_KEY, tab)
      if (window.location.hash !== `#${tab}`) {
        window.history.replaceState(null, '', `#${tab}`)
      }
    }
  }, [])

  const setActiveServiceId = useCallback((id: string) => {
    setActiveServiceIdState(id)
    setFocusedClientId(null)
    setFocusedDialogId(null)
    setFocusedWorkflowId(null)
    setFocusedRunId(null)
    if (typeof window !== 'undefined') {
      if (id) {
        window.localStorage.setItem(SERVICE_STORAGE_KEY, id)
      } else {
        window.localStorage.removeItem(SERVICE_STORAGE_KEY)
      }
    }
  }, [])

  useEffect(() => {
    restoreCopilotSessionOnce()
  }, [])

  useEffect(() => {
    const onHashChange = () => {
      const fromHash = window.location.hash.replace(/^#/, '')
      if (isNavTab(fromHash)) {
        setActiveTabState(fromHash)
        window.localStorage.setItem(TAB_STORAGE_KEY, fromHash)
      }
    }
    window.addEventListener('hashchange', onHashChange)
    return () => window.removeEventListener('hashchange', onHashChange)
  }, [])

  useEffect(() => {
    if (!servicesQuery.data) return
    if (services.length === 0) {
      if (activeServiceId) setActiveServiceId('')
      return
    }
    if (!activeServiceId || !services.some((s) => s.id === activeServiceId)) {
      setActiveServiceId(services[0].id)
    }
  }, [services, servicesQuery.data, activeServiceId, setActiveServiceId])

  const activeService = useMemo(
    () => services.find((s) => s.id === activeServiceId),
    [services, activeServiceId],
  )

  const selectServiceAndGo = useCallback(
    (serviceId: string, tab: NavTab) => {
      setActiveServiceId(serviceId)
      setActiveTab(tab)
    },
    [setActiveServiceId, setActiveTab],
  )

  const openService = useCallback(
    (serviceId: string) => {
      setActiveServiceId(serviceId)
      setInspectServiceId(serviceId)
      setActiveTab('services')
    },
    [setActiveServiceId, setActiveTab],
  )

  const openClientDialogs = useCallback(
    (clientId: string) => {
      setFocusedClientId(clientId)
      setActiveTab('dialogs')
    },
    [setActiveTab],
  )

  const openDialogById = useCallback(
    (dialogId: string, serviceId?: string) => {
      if (serviceId && serviceId !== activeServiceId) {
        setActiveServiceId(serviceId)
      }
      setFocusedClientId(null)
      setFocusedDialogId(dialogId)
      setActiveTab('dialogs')
    },
    [activeServiceId, setActiveServiceId, setActiveTab],
  )

  const openWorkflow = useCallback(
    (workflowId: string, serviceId?: string) => {
      if (serviceId && serviceId !== activeServiceId) {
        setActiveServiceId(serviceId)
      }
      setFocusedWorkflowId(workflowId)
      setActiveTab('scenarios')
    },
    [activeServiceId, setActiveServiceId, setActiveTab],
  )

  const openScenarioRun = useCallback(
    (runId: string, opts?: { workflowId?: string; serviceId?: string }) => {
      if (opts?.serviceId && opts.serviceId !== activeServiceId) {
        setActiveServiceId(opts.serviceId)
      }
      if (opts?.workflowId) {
        setFocusedWorkflowId(opts.workflowId)
      }
      setFocusedRunId(runId)
      setActiveTab('scenarios')
    },
    [activeServiceId, setActiveServiceId, setActiveTab],
  )

  const clearInspectServiceId = useCallback(() => setInspectServiceId(null), [])
  const clearFocusedClientId = useCallback(() => setFocusedClientId(null), [])
  const clearFocusedDialogId = useCallback(() => setFocusedDialogId(null), [])
  const clearFocusedWorkflowId = useCallback(() => setFocusedWorkflowId(null), [])
  const clearFocusedRunId = useCallback(() => setFocusedRunId(null), [])

  const value = useMemo<AppStateContextValue>(
    () => ({
      activeTab,
      setActiveTab,
      services,
      servicesLoading: servicesQuery.isLoading,
      ownersTotal: ownersQuery.data?.total,
      activeServiceId,
      activeService,
      setActiveServiceId,
      selectServiceAndGo,
      inspectServiceId,
      clearInspectServiceId,
      openService,
      focusedClientId,
      clearFocusedClientId,
      openClientDialogs,
      focusedDialogId,
      clearFocusedDialogId,
      openDialogById,
      focusedWorkflowId,
      clearFocusedWorkflowId,
      openWorkflow,
      focusedRunId,
      clearFocusedRunId,
      openScenarioRun,
    }),
    [
      activeTab,
      setActiveTab,
      services,
      servicesQuery.isLoading,
      ownersQuery.data?.total,
      activeServiceId,
      activeService,
      setActiveServiceId,
      selectServiceAndGo,
      inspectServiceId,
      clearInspectServiceId,
      openService,
      focusedClientId,
      clearFocusedClientId,
      openClientDialogs,
      focusedDialogId,
      clearFocusedDialogId,
      openDialogById,
      focusedWorkflowId,
      clearFocusedWorkflowId,
      openWorkflow,
      focusedRunId,
      clearFocusedRunId,
      openScenarioRun,
    ],
  )

  return <AppStateContext.Provider value={value}>{children}</AppStateContext.Provider>
}

export function useAppState(): AppStateContextValue {
  const ctx = useContext(AppStateContext)
  if (!ctx) throw new Error('useAppState must be used inside AppStateProvider')
  return ctx
}
