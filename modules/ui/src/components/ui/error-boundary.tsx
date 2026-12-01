import { AlertTriangle, RotateCcw, Terminal } from 'lucide-react'
import { Component, type ErrorInfo, type ReactNode } from 'react'
import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { setDebugDrawerOpen } from '@/lib/debug-log'

interface ErrorBoundaryProps {
  children: ReactNode
  resetKey?: string | number
  title?: string
}

interface ErrorBoundaryState {
  error: Error | null
}

export class ErrorBoundary extends Component<ErrorBoundaryProps, ErrorBoundaryState> {
  state: ErrorBoundaryState = { error: null }

  static getDerivedStateFromError(error: Error): ErrorBoundaryState {
    return { error }
  }

  componentDidCatch(error: Error, info: ErrorInfo) {
    console.error('[System1 UI ErrorBoundary]', error, info.componentStack)
  }

  componentDidUpdate(prevProps: ErrorBoundaryProps) {
    if (prevProps.resetKey !== this.props.resetKey && this.state.error) {
      this.setState({ error: null })
    }
  }

  private handleReset = () => {
    this.setState({ error: null })
  }

  render() {
    const { error } = this.state
    if (!error) return this.props.children

    return (
      <div className="mx-auto max-w-2xl p-6">
        <Card className="p-6 space-y-4">
          <div className="flex items-start gap-3">
            <AlertTriangle className="mt-0.5 h-5 w-5 shrink-0 text-domain-danger" />
            <div className="min-w-0 space-y-1">
              <h2 className="text-sm font-semibold text-foreground">
                {this.props.title || 'Ошибка рендера компонента'}
              </h2>
              <p className="break-words font-mono text-xs text-muted">{error.message}</p>
            </div>
          </div>

          <div className="flex flex-wrap items-center gap-2 pt-1">
            <Button size="sm" onClick={this.handleReset}>
              <RotateCcw className="h-3.5 w-3.5" />
              Перезагрузить компонент
            </Button>
            <Button size="sm" variant="secondary" onClick={() => setDebugDrawerOpen(true)}>
              <Terminal className="h-3.5 w-3.5" />
              Открыть API Log
            </Button>
          </div>
        </Card>
      </div>
    )
  }
}
