import { motion } from 'motion/react'
import { AppShell } from '@/components/layout/AppShell'
import { ErrorBoundary } from '@/components/ui'
import { ChannelsPage } from '@/features/channels/ChannelsPage'
import { ClientsPage } from '@/features/clients/ClientsPage'
import { CopilotPage } from '@/features/copilot/CopilotPage'
import { DialogsPage } from '@/features/dialogs/DialogsPage'
import { OwnersPage } from '@/features/owners/OwnersPage'
import { ServicesPage } from '@/features/services/ServicesPage'
import { useAppState } from '@/lib/app-state'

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
          {activeTab === 'owners' && <OwnersPage />}
          {activeTab === 'services' && <ServicesPage />}
          {activeTab === 'channels' && <ChannelsPage />}
          {activeTab === 'clients' && <ClientsPage />}
          {activeTab === 'dialogs' && <DialogsPage />}
          {activeTab === 'copilot' && <CopilotPage />}
        </ErrorBoundary>
      </motion.div>
    </AppShell>
  )
}
