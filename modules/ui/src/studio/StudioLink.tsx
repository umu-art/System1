import type { ComponentProps } from 'react'
import { navigate } from '@/lib/router'
import { studioPath, type Destination } from './routes'

type Props = Omit<ComponentProps<'a'>, 'href' | 'onClick'> & {
  serviceId: string
  route: Destination
  onFollow?: () => void
}

// Keep browser link actions (copy, middle click, Cmd/Ctrl-click, new tab).
export function StudioLink({ serviceId, route, onFollow, ...props }: Props) {
  const href = serviceId ? studioPath(serviceId, route) : undefined
  return (
    <a
      {...props}
      href={href}
      data-studio-link=""
      onClick={(event) => {
        if (
          event.defaultPrevented ||
          event.button !== 0 ||
          event.metaKey ||
          event.ctrlKey ||
          event.shiftKey ||
          event.altKey
        )
          return
        event.preventDefault()
        if (onFollow) onFollow()
        else if (href) navigate(href)
      }}
    />
  )
}
