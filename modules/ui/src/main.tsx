import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { lazy, StrictMode, Suspense } from 'react'
import { createRoot } from 'react-dom/client'
import { Toaster } from 'sonner'
import './index.css'
import { ThemeProvider, useTheme } from '@/lib/theme'
import { Root } from './Root'

const Preview = import.meta.env.DEV && import.meta.env.VITE_PRESET_PREVIEW === '1' && window.location.pathname === '/preset-preview'
  ? lazy(() => import('@/features/scenarios/PresetPreview'))
  : null

const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      retry: 1,
      refetchOnWindowFocus: false,
    },
  },
})

function ThemedToaster() {
  const { theme } = useTheme()
  return (
    <Toaster
      theme={theme}
      position="bottom-right"
      toastOptions={{
        className: 'border border-border bg-surface text-foreground font-sans text-xs',
      }}
    />
  )
}

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <QueryClientProvider client={queryClient}>
      <ThemeProvider>
        <Suspense fallback={<p className="p-6">Загрузка…</p>}>{Preview ? <Preview /> : <Root />}</Suspense>
        <ThemedToaster />
      </ThemeProvider>
    </QueryClientProvider>
  </StrictMode>,
)
