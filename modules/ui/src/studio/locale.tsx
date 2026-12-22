import {
  createContext,
  useContext,
  useLayoutEffect,
  useMemo,
  useState,
  type ReactNode,
} from 'react'
import { readPreference, savePreference } from './version'

export type Locale = 'en' | 'ru'

interface LocaleContextValue {
  locale: Locale
  setLocale: (locale: Locale) => void
  t: (ru: string, en: string) => string
}

const LocaleContext = createContext<LocaleContextValue | null>(null)

const guest = 'guest'

function initialLocale(ownerId: string): Locale {
  const saved = readPreference(ownerId, 'locale') ?? readPreference(guest, 'locale')
  if (saved === 'en' || saved === 'ru') return saved
  return navigator.language.split('-')[0].toLowerCase() === 'ru' ? 'ru' : 'en'
}

export function LocaleProvider({
  ownerId = guest,
  children,
}: {
  ownerId?: string
  children: ReactNode
}) {
  const [locale, updateLocale] = useState(() => initialLocale(ownerId))

  useLayoutEffect(() => {
    const html = document.documentElement
    const previous = html.lang
    html.lang = locale
    return () => {
      html.lang = previous
    }
  }, [locale])

  const value = useMemo<LocaleContextValue>(
    () => ({
      locale,
      setLocale(next) {
        savePreference(ownerId, 'locale', next)
        updateLocale(next)
      },
      t: (ru, en) => (locale === 'ru' ? ru : en),
    }),
    [locale, ownerId],
  )

  return <LocaleContext.Provider value={value}>{children}</LocaleContext.Provider>
}

export function useLocale() {
  const context = useContext(LocaleContext)
  if (!context) throw new Error('useLocale must be used inside LocaleProvider')
  return context
}
