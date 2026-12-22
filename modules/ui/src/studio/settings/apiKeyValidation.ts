export const issueText = {
  addressRequired: ['Укажите адрес API.', 'Enter the API address.'],
  https: ['Начните адрес с https://.', 'Start the address with https://.'],
  address: [
    'Укажите домен и, если нужен, порт. Например, https://api.example.com.',
    'Enter a host and optional port, for example https://api.example.com.',
  ],
  credentials: [
    'Уберите логин и пароль из адреса.',
    'Remove the username and password from the address.',
  ],
  path: [
    'Уберите путь, параметры и слеш после домена. Например, https://api.example.com.',
    'Remove the path, query and trailing slash. For example, https://api.example.com.',
  ],
  addressLength: [
    'Адрес слишком длинный. Максимум 1024 символа.',
    'Use at most 1,024 characters for the address.',
  ],
  nameRequired: [
    'Придумайте имя ключа, например api_key.',
    'Give the key a name, for example api_key.',
  ],
  firstLetter: [
    'Начните имя со строчной латинской буквы (a–z).',
    'Start the name with a lowercase letter (a–z).',
  ],
  characters: [
    'В имени допустимы только a–z, цифры, дефис и нижнее подчёркивание.',
    'Use only a–z, digits, hyphens and underscores in the name.',
  ],
  nameLength: ['Сократите имя до 64 символов.', 'Shorten the name to 64 characters or fewer.'],
  duplicate: [
    'Для этого адреса уже есть ключ с таким именем. Выберите другое имя или замените ключ в списке.',
    'This address already has a key with this name. Choose another name or replace the existing key in the list.',
  ],
  secretRequired: [
    'Вставьте ключ из внешнего сервиса.',
    'Paste the key from the external service.',
  ],
  spaces: [
    'Уберите пробелы в начале и конце ключа.',
    'Remove spaces from the start and end of the key.',
  ],
  controls: [
    'В ключе есть управляющие символы. Вставьте его одной строкой без табуляции.',
    'The key contains control characters. Paste it on one line without tabs.',
  ],
  secretLength: [
    'Ключ слишком длинный. Максимум 2048 байт.',
    'The key is too long. Use at most 2,048 bytes.',
  ],
  rejectedOrigin: [
    'Сервер отклонил адрес. Укажите HTTPS-адрес без пути и параметров.',
    'The server rejected the address. Enter an HTTPS address without a path or query.',
  ],
  rejectedSecret: [
    'Сервер отклонил значение ключа. Скопируйте его заново из внешнего сервиса.',
    'The server rejected the key value. Copy it again from the external service.',
  ],
  rejectedPair: [
    'Сервер отклонил имя или значение ключа. Проверьте имя и скопируйте ключ заново.',
    'The server rejected the key name or value. Check the name and copy the key again.',
  ],
} as const

export type KeyField = 'origin' | 'name' | 'secret'
export type KeyIssues = Partial<Record<KeyField, keyof typeof issueText>>

function validateOrigin(raw: string, issues: KeyIssues) {
  const input = raw.trim()
  if (!input) issues.origin = 'addressRequired'
  else if (!/^https:\/\//i.test(input)) issues.origin = 'https'
  else if (/[/?#]/.test(input.slice(8))) issues.origin = 'path'
  else if (input.includes('@')) issues.origin = 'credentials'
  else if (/[\\\s%]/.test(input) || input.endsWith(':')) issues.origin = 'address'
  else {
    try {
      const { origin } = new URL(input)
      if (origin.length <= 1024) return origin
      issues.origin = 'addressLength'
    } catch {
      issues.origin = 'address'
    }
  }
  return ''
}

// Match the workflow engine's validation, including the UTF-8 byte limit.
// Keep the secret out of the result, even when validation fails.
export function validateApiKey(rawOrigin: string, rawName: string, secret: string) {
  const issues = validateSecret(secret)
  const origin = validateOrigin(rawOrigin, issues)
  const name = rawName.trim()
  if (!name) issues.name = 'nameRequired'
  else if (!/^[a-z]/.test(name)) issues.name = 'firstLetter'
  else if (/[^a-z0-9_-]/.test(name)) issues.name = 'characters'
  else if (name.length > 64) issues.name = 'nameLength'

  return { origin, name, issues }
}

export function validateSecret(secret: string): KeyIssues {
  const issues: KeyIssues = {}
  if (!secret) issues.secret = 'secretRequired'
  else if (/[\x00-\x1f\x7f]/.test(secret)) issues.secret = 'controls'
  else if (/^\p{White_Space}|\p{White_Space}$/u.test(secret)) issues.secret = 'spaces'
  else if (new TextEncoder().encode(secret).length > 2048) issues.secret = 'secretLength'

  return issues
}

// The current Go endpoint has no error codes for individual fields. Only
// recognize its fixed messages. Never render arbitrary server text or values.
export function rejectedFields(body: unknown, replacing: boolean): KeyIssues | undefined {
  if (!body || typeof body !== 'object' || !('message' in body)) return
  switch (body.message) {
    case 'Требуется HTTPS-адрес API без пути или параметров':
      return replacing ? undefined : { origin: 'rejectedOrigin' }
    case 'Укажите ключи API':
      return { secret: 'rejectedSecret' }
    case 'Некорректное имя или значение ключа API':
      return { secret: replacing ? 'rejectedSecret' : 'rejectedPair' }
  }
}
