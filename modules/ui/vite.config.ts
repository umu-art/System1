import { globalAgent as httpsAgent } from 'node:https'
import { fileURLToPath, URL } from 'node:url'
import tailwindcss from '@tailwindcss/vite'
import react from '@vitejs/plugin-react'
import { defineConfig } from 'vite'

const localCopilotTarget = process.env.VITE_LOCAL_COPILOT
if (localCopilotTarget) {
  const target = new URL(localCopilotTarget)
  if (!['localhost', '127.0.0.1', '[::1]'].includes(target.hostname) || target.protocol !== 'http:') {
    throw new Error('VITE_LOCAL_COPILOT must be a local HTTP URL')
  }
}
const apiTarget = process.env.VITE_API_TARGET || localCopilotTarget || 'https://stage.system1.pro'

export default defineConfig({
  plugins: [react(), tailwindcss()],
  resolve: {
    alias: {
      '@': fileURLToPath(new URL('./src', import.meta.url)),
    },
  },
  build: {
    rolldownOptions: {
      output: {
        manualChunks(id) {
          if (id.includes('node_modules/react/') || id.includes('node_modules/react-dom/')) {
            return 'vendor-react'
          }
          if (id.includes('node_modules/motion/') || id.includes('node_modules/framer-motion/')) {
            return 'vendor-motion'
          }
          if (id.includes('node_modules/radix-ui/') || id.includes('node_modules/lucide-react/')) {
            return 'vendor-ui'
          }
          if (id.includes('node_modules/beautiful-mermaid/') || id.includes('node_modules/elkjs/')) {
            return 'vendor-mermaid'
          }
          if (id.includes('api/build/ts-s1-ui-api')) {
            return 's1-ui-api'
          }
        },
      },
    },
  },
  server: {
    proxy: {
      ...(localCopilotTarget && {
        '/api/scenario-builder/beta': {
          target: localCopilotTarget,
          changeOrigin: true,
          rewrite: (path: string) => path.replace(/^\/api\/scenario-builder/, ''),
        },
      }),
      '/api': {
        target: apiTarget,
        changeOrigin: true,
        secure: true,
        // Vite otherwise uses agent: false, bypassing Node's environment proxy.
        agent:
          process.env.NODE_USE_ENV_PROXY === '1' && apiTarget.startsWith('https:')
            ? httpsAgent
            : undefined,
      },
    },
  },
})
