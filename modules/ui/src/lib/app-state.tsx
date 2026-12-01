import { useQuery } from '@tanstack/react-query'
import { createContext, useContext, useEffect, useState, type ReactNode } from 'react'
import type { ServiceDto } from 's1-ui-api'
import { servicesApi } from '@/lib/api'

export type NavTab = 'owners' | 'services' | 'channels' | 'clients' | 'dialogs' | 'copilot'

interface AppStateContextValue {
  activeTab: NavTab
  setActiveTab: (tab: NavTab) => void
  services: ServiceDto[]
  servicesLoading: boolean
  activeServiceId: string
  activeService: ServiceDto | undefined
  setActiveServiceId: (id: string) => void
  selectServiceAndGo: (serviceId: string, tab: NavTab) => void
  inspectServiceId: string | null
  clearInspectServiceId: () => void
  openService: (serviceId: string) => void
}

const AppStateContext = createContext<AppStateContextValue | null>(null)

export function AppStateProvider({ children }: { children: ReactNode }) {
  const [activeTab, setActiveTab] = useState<NavTab>('owners')
  const [activeServiceId, setActiveServiceId] = useState<string>('')
  const [inspectServiceId, setInspectServiceId] = useState<string | null>(null)

  const servicesQuery = useQuery({
    queryKey: ['services'],
    queryFn: () => servicesApi.listServices({ page: 0, size: 100 }),
  })

  const services = servicesQuery.data?.items ?? []

  useEffect(() => {
    if (services.length === 0) return
    if (!activeServiceId || !services.some((s) => s.id === activeServiceId)) {
      setActiveServiceId(services[0].id)
    }
  }, [services, activeServiceId])

  const activeService = services.find((s) => s.id === activeServiceId)

  const selectServiceAndGo = (serviceId: string, tab: NavTab) => {
    setActiveServiceId(serviceId)
    setActiveTab(tab)
  }

  const openService = (serviceId: string) => {
    setActiveServiceId(serviceId)
    setInspectServiceId(serviceId)
    setActiveTab('services')
  }

  const clearInspectServiceId = () => setInspectServiceId(null)

  return (
    <AppStateContext.Provider
      value={{
        activeTab,
        setActiveTab,
        services,
        servicesLoading: servicesQuery.isLoading,
        activeServiceId,
        activeService,
        setActiveServiceId,
        selectServiceAndGo,
        inspectServiceId,
        clearInspectServiceId,
        openService,
      }}
    >
      {children}
    </AppStateContext.Provider>
  )
}

export function useAppState(): AppStateContextValue {
  const ctx = useContext(AppStateContext)
  if (!ctx) throw new Error('useAppState must be used inside AppStateProvider')
  return ctx
}
