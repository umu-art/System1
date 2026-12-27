export type InputMode = 'template' | 'expression'

export type ExpressionContext =
  | 'value'
  | 'predicate'
  | 'assignment'
  | 'listItem'
  | 'listPredicate'
  | 'poll'
  | 'httpFile'

// Mirrors expressions.Template. A map or a quoted "}}" can be part of a substitution.
export function templateParts(value: string) {
  const parts: { start: number; end: number; closed: boolean }[] = []
  for (let offset = 0; offset < value.length; ) {
    const open = value.indexOf('{{', offset)
    if (open < 0) break
    const start = open + 2
    let depth = 0
    let quote = ''
    let end = start
    for (; end < value.length; end++) {
      const c = value[end]
      if (quote) {
        if (c === '\\') end++
        else if (c === quote) quote = ''
      } else if (c === '"' || c === "'") quote = c
      else if (c === '{') depth++
      else if (c === '}' && depth) depth--
      else if (c === '}' && value[end + 1] === '}') break
    }
    const closed = end < value.length
    parts.push({ start, end: closed ? end : value.length, closed })
    offset = end + 2
  }
  return parts
}

export function insertPath(
  value: string,
  mode: InputMode,
  path: string,
  start: number,
  end: number,
) {
  let insert = path
  if (mode === 'template') {
    const part = templateParts(value).find((p) => p.start <= start && end <= p.end)
    if (!part) insert = `{{ ${path} }}`
    else if (!part.closed && end === value.length) insert += ' }}'
  }
  return { value: value.slice(0, start) + insert + value.slice(end), caret: start + insert.length }
}

// Workflow IDs may be UUIDs or include punctuation. They are map keys, never raw CEL input.
const identifier = /^[a-zA-Z_][a-zA-Z_0-9]*$/
const reserved = new Set(
  'true false null in as break const continue else for function if import let loop package namespace return var void while'.split(
    ' ',
  ),
)

export function celPath([root, ...keys]: string[]) {
  return (
    root +
    keys
      .map((key) =>
        identifier.test(key) && !reserved.has(key) ? '.' + key : '[' + JSON.stringify(key) + ']',
      )
      .join('')
  )
}

const scopes = new Set(['steps', 'state', 'input', 'dialog', 'event', 'response', 'it', 'value'])

// A conservative scan for literal paths, not a CEL compiler. Never evaluate author code.
// Skip comments, strings, method names, optional accesses and user-defined macro bindings.
function tokens(source: string, positions?: number[]) {
  const result: string[] = []
  for (let i = 0; i < source.length; ) {
    const c = source[i]
    if (/\s/.test(c)) {
      i++
    } else if (source.startsWith('//', i)) {
      const newline = source.indexOf('\n', i)
      if (newline < 0) break
      i = newline + 1
    } else if (c === '"' || c === "'") {
      const delimiter = source.startsWith(c.repeat(3), i) ? c.repeat(3) : c
      const start = i
      i += delimiter.length
      while (i < source.length && !source.startsWith(delimiter, i)) {
        if (source[i] === '\\') i++
        i++
      }
      i += delimiter.length
      positions?.push(start)
      result.push(source.slice(start, i))
    } else if (/[a-zA-Z_]/.test(c)) {
      const start = i++
      while (i < source.length && /[a-zA-Z_0-9]/.test(source[i])) i++
      positions?.push(start)
      result.push(source.slice(start, i))
    } else {
      positions?.push(i)
      result.push(source[i++])
    }
  }
  return result
}

function keyLiteral(token: string) {
  if (/^'[^'\\]*'$/.test(token)) return token.slice(1, -1)
  if (token.startsWith('"')) {
    try {
      const key: unknown = JSON.parse(token)
      if (typeof key === 'string') return key
    } catch {
      // CEL allows escapes beyond JSON. Leave ambiguous keys to the validator.
    }
  }
}

export function staticPaths(source: string) {
  return scanPaths(source)
}

type PathVisitor = (path: string[], start: number, end: number) => void
function scanPaths(source: string, visit?: PathVisitor) {
  const positions = visit ? ([] as number[]) : undefined
  const parts = tokens(source, positions)
  const paths: string[][] = []
  const bound = new Map<string, number>()
  let level = 0
  for (let i = 0; i < parts.length; i++) {
    const root = parts[i]
    if (root === '(') level++
    if (root === ')') {
      for (const [name, depth] of bound) if (depth === level) bound.delete(name)
      level--
    }
    if (
      !scopes.has(root) ||
      parts[i - 1] === '.' ||
      (parts[i - 1] === '?' && parts[i - 2] === '.') ||
      bound.has(root)
    )
      continue
    if (!visit && parts[i - 1] === '(' && parts[i - 2] === 'has') continue
    if (
      parts[i - 1] === '(' &&
      parts[i + 1] === ',' &&
      ['bind', 'map', 'filter', 'exists', 'exists_one', 'all'].includes(parts[i - 2])
    ) {
      bound.set(root, level)
      continue
    }
    const keys = [root]
    for (let j = i + 1; j < parts.length; ) {
      if (
        parts[j] === '.' &&
        parts[j + 1] &&
        identifier.test(parts[j + 1]) &&
        parts[j + 2] !== '('
      ) {
        keys.push(parts[j + 1])
        j += 2
      } else if (parts[j] === '[' && parts[j + 2] === ']') {
        const key = keyLiteral(parts[j + 1])
        if (key === undefined) break
        keys.push(key)
        j += 3
      } else break
      if (visit && positions) visit(keys, positions[i], positions[j - 1] + parts[j - 1].length)
    }
    paths.push(keys)
  }
  return paths
}

// Catch only mistakes that can be identified without evaluating the formula.
// The CEL compiler on the server remains authoritative for syntax and types.
export function predicateProblem(source: string, locale: 'ru' | 'en') {
  const ru = locale === 'ru'
  if ([...source].length > 8192)
    return ru
      ? 'Сократите выражение до 8192 символов.'
      : 'Shorten the expression to 8192 characters.'
  const parts = tokens(source)
  if (!parts.length) return ru ? 'Введите условие.' : 'Enter a condition.'
  if (
    (parts.length === 1 && (/^["']/.test(parts[0]) || parts[0] === 'null')) ||
    /^-?\d+(?:\.\d+)?(?:[eE][+-]?\d+)?[uU]?$/.test(source.trim())
  ) {
    return ru
      ? 'Сравните значение с другим. Условие должно вернуть «да» или «нет».'
      : 'Compare this value with another one. A condition must return true or false.'
  }
  const endings = new Map([
    ['(', ')'],
    ['[', ']'],
    ['{', '}'],
  ])
  const stack: string[] = []
  const brackets = ru
    ? 'Проверьте парные скобки в условии.'
    : 'Check the matching brackets in the condition.'
  for (let i = 0; i < parts.length; i++) {
    const token = parts[i]
    if ((token === '&' || token === '|') && parts[i + 1] === token) {
      // The formula editor can open on a blank first or middle comparison.
      // Ignore quoted operators and comments, already handled by tokens().
      if (!i || /^[=><!&|+*/%?:,(]$/.test(parts[i - 1])) {
        return ru
          ? 'Заполните сравнение перед оператором.'
          : 'Complete the comparison before the operator.'
      }
    }
    if (endings.has(token)) stack.push(endings.get(token)!)
    if (/^[)\]}]$/.test(token) && stack.pop() !== token) return brackets
    if (token === '=' && parts[i + 1] !== '=' && !['!', '<', '>', '='].includes(parts[i - 1])) {
      return ru
        ? 'Для сравнения используйте == вместо =.'
        : 'Use == to compare values instead of =.'
    }
  }
  if (stack.length) return brackets
  if (/^[=><!&|+*/%?:,.-]$/.test(parts.at(-1)!))
    return ru ? 'Завершите условие после оператора.' : 'Finish the condition after the operator.'
}

export function replacePath(source: string, from: string, to: string) {
  const original = from.split('.')
  const replacement = celPath(to.split('.'))
  let result = '',
    offset = 0
  scanPaths(source, (path, start, end) => {
    if (
      start < offset ||
      path.length !== original.length ||
      path.some((key, i) => key !== original[i])
    )
      return
    result += source.slice(offset, start) + replacement
    offset = end
  })
  return result + source.slice(offset)
}
