import { clsx, type ClassValue } from 'clsx'
import { twMerge } from 'tailwind-merge'

export function cn(...inputs: ClassValue[]) {
  return twMerge(clsx(inputs))
}

export function lastActivityAt(dialog: { lastMessageAt?: Date; created: Date }): Date {
  const { lastMessageAt, created } = dialog
  return lastMessageAt && lastMessageAt > created ? lastMessageAt : created
}

export function formatTime(date: Date | string | undefined): string {
  if (!date) return '—'
  const d = typeof date === 'string' ? new Date(date) : date
  if (Number.isNaN(d.getTime())) return '—'
  return d.toLocaleTimeString('ru-RU', { hour: '2-digit', minute: '2-digit' })
}

export function formatDateTime(date: Date | string | undefined): string {
  if (!date) return '—'
  const d = typeof date === 'string' ? new Date(date) : date
  if (Number.isNaN(d.getTime())) return '—'
  return d.toLocaleString('ru-RU', {
    day: '2-digit',
    month: 'short',
    hour: '2-digit',
    minute: '2-digit',
  })
}

export function shortUuid(id: string | undefined): string {
  if (!id) return '—'
  return id.length > 13 ? `${id.slice(0, 8)}…${id.slice(-4)}` : id
}

export function getInitials(
  primary?: string,
  secondary?: string,
  fallback = '??',
): string {
  const first = primary?.trim() ?? ''
  const second = secondary?.trim() ?? ''
  if (first && second) {
    return `${first[0]}${second[0]}`.toUpperCase()
  }
  const parts = first.split(/\s+/).filter(Boolean)
  if (parts.length >= 2) {
    return `${parts[0][0]}${parts[1][0]}`.toUpperCase()
  }
  if (first) {
    return first.slice(0, 2).toUpperCase()
  }
  return fallback
}

type OwnerNames = { firstName?: string; lastName?: string; email: string }

function fullName(owner: OwnerNames): string {
  return [owner.firstName, owner.lastName].filter(Boolean).join(' ')
}

// ownerName возвращает имя и фамилию владельца, а если их нет — email.
export function ownerName(owner: OwnerNames): string {
  return fullName(owner) || owner.email
}

// ownerLabel возвращает имя владельца вместе с email, чтобы его нельзя было спутать с другим.
export function ownerLabel(owner: OwnerNames): string {
  const name = fullName(owner)
  return name ? `${name} (${owner.email})` : owner.email
}

// hasOwnerName сообщает, заполнено ли у владельца имя или фамилия.
export function hasOwnerName(owner: OwnerNames): boolean {
  return fullName(owner) !== ''
}
