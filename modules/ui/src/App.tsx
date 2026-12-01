import { Loader2 } from 'lucide-react'
import { motion } from 'motion/react'
import { lazy, Suspense } from 'react'
import { AppShell } from '@/components/layout/AppShell'
import { ErrorBoundary } from '@/components/ui'
import { useAppState } from '@/lib/app-state'

const OwnersPage = lazy(() =>
  import('@/features/owners/OwnersPage').then((m) => ({ default: m.OwnersPage })),
)
const ServicesPage = lazy(() =>
  import('@/features/services/ServicesPage').then((m) => ({ default: m.ServicesPage })),
)
const ChannelsPage = lazy(() =>
  import('@/features/channels/ChannelsPage').then((m) => ({ default: m.ChannelsPage })),
)
const ClientsPage = lazy(() =>
  import('@/features/clients/ClientsPage').then((m) => ({ default: m.ClientsPage })),
)
const DialogsPage = lazy(() =>
  import('@/features/dialogs/DialogsPage').then((m) => ({ default: m.DialogsPage })),
)
const ScenariosPage = lazy(() =>
  import('@/features/scenarios/ScenariosPage').then((m) => ({ default: m.ScenariosPage })),
)
const BlockCatalogPage = lazy(() =>
  import('@/features/blocks/BlockCatalogPage').then((m) => ({ default: m.BlockCatalogPage })),
)
const CopilotPage = lazy(() =>
  import('@/features/copilot/CopilotPage').then((m) => ({ default: m.CopilotPage })),
)

function PageFallback() {
  return (
    <div className="flex h-full min-h-[240px] items-center justify-center text-xs text-muted">
      <Loader2 className="h-4 w-4 animate-spin" />
    </div>
  )
}

export default function App() {
  const { activeTab } = useAppState()

  return (
    <AppShell>
      <motion.div
        key={activeTab}
        initial={{ opacity: 0 }}
        animate={{ opacity: 1 }}
        transition={{ duration: 0.12 }}
        className="h-full"
      >
        <ErrorBoundary resetKey={activeTab} title="Раздел временно недоступен">
          <Suspense fallback={<PageFallback />}>
            {activeTab === 'owners' && <OwnersPage />}
            {activeTab === 'services' && <ServicesPage />}
            {activeTab === 'blocks' && <BlockCatalogPage />}
            {activeTab === 'channels' && <ChannelsPage />}
            {activeTab === 'clients' && <ClientsPage />}
            {activeTab === 'dialogs' && <DialogsPage />}
            {activeTab === 'scenarios' && <ScenariosPage />}
            {activeTab === 'copilot' && <CopilotPage />}
          </Suspense>
        </ErrorBoundary>
      </motion.div>
    </AppShell>
  )
}
