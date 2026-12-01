import { AnimatePresence, motion } from 'motion/react'
import { AppShell } from '@/components/layout/AppShell'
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
      <AnimatePresence mode="wait">
        <motion.div
          key={activeTab}
          initial={{ opacity: 0, y: 6 }}
          animate={{ opacity: 1, y: 0 }}
          exit={{ opacity: 0, y: -4 }}
          transition={{ duration: 0.16, ease: [0.22, 1, 0.36, 1] }}
          className="h-full"
        >
          {activeTab === 'owners' && <OwnersPage />}
          {activeTab === 'services' && <ServicesPage />}
          {activeTab === 'channels' && <ChannelsPage />}
          {activeTab === 'clients' && <ClientsPage />}
          {activeTab === 'dialogs' && <DialogsPage />}
          {activeTab === 'copilot' && <CopilotPage />}
        </motion.div>
      </AnimatePresence>
    </AppShell>
  )
}
