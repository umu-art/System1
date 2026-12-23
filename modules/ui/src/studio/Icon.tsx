import { Workflow } from 'lucide-react'
import type { SVGProps } from 'react'
import { iconPaths } from './iconPaths'

export type IconName = keyof typeof iconPaths | 'workflow'

type IconProps = Omit<SVGProps<SVGSVGElement>, 'name'> & {
  name: IconName
  size?: number
}

export function Icon({ name, size = 18, ...props }: IconProps) {
  const attributes: SVGProps<SVGSVGElement> = {
    'aria-hidden': props['aria-label'] ? undefined : true,
    role: props['aria-label'] ? 'img' : undefined,
    width: size,
    height: size,
    viewBox: '0 0 24 24',
    fill: 'none',
    stroke: 'currentColor',
    strokeWidth: name === 'more' ? 3 : 1.7,
    strokeLinecap: 'round',
    strokeLinejoin: 'round',
    ...props,
  }
  if (name === 'workflow') return <Workflow size={size} {...attributes} />
  return (
    <svg {...attributes}>
      <path d={iconPaths[name]} />
    </svg>
  )
}
