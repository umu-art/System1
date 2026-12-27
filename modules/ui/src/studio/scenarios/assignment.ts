import { readJSON, translate, writePath, type Locale, type Translate } from './blocks/shared.ts'

export type Assignment = Record<string, unknown>
export const assignmentGroups = {
  basic: ['set', 'set_if_empty', 'increment', 'decrement', 'toggle', 'unset'],
  list: ['append', 'prepend', 'remove_where', 'update_where', 'upsert_by'],
  collection: ['clear', 'merge'],
} as const
export const assignmentOps = Object.values(assignmentGroups).flat()
export type Op = (typeof assignmentOps)[number]

export function assignmentLabels(t: Translate): Record<Op, string> {
  return {
    set: t('Записать', 'Set'),
    set_if_empty: t('Записать, если пусто', 'Set if empty'),
    increment: t('Прибавить', 'Increment'),
    decrement: t('Вычесть', 'Decrement'),
    toggle: t('Переключить да / нет', 'Toggle yes / no'),
    unset: t('Удалить значение', 'Unset value'),
    append: t('Добавить в конец списка', 'Append to list'),
    prepend: t('Добавить в начало списка', 'Prepend to list'),
    remove_where: t('Удалить по условию', 'Remove matching items'),
    update_where: t('Изменить по условию', 'Update matching items'),
    upsert_by: t('Добавить или обновить по ключу', 'Add or update by key'),
    clear: t('Очистить список или объект', 'Clear list or object'),
    merge: t('Объединить объекты', 'Merge objects'),
  }
}

const numeric = (op: string) => op === 'increment' || op === 'decrement'
const insert = (op: string) => op === 'append' || op === 'prepend'
const byCondition = (op: string) => op === 'remove_where' || op === 'update_where'
const objectValue = (op: string) => op === 'merge' || op === 'upsert_by'
const expression = (value: unknown) => typeof value === 'string' && value.trim() !== ''
// Plain text in an assignment is a quoted JSON string. It cannot become a
// numeric delta or an object when the author switches the operation. Leave
// arbitrary expressions (including dynamic references) to the CEL validator.
function accepts(value: unknown, type: 'number' | 'object') {
  if (typeof value !== 'string') return type === 'number' && Number.isFinite(value)
  if (!value.trim()) return false
  const literal = readJSON(value)
  if (literal === undefined) return true
  return type === 'number'
    ? Number.isFinite(literal)
    : literal !== null && typeof literal === 'object' && !Array.isArray(literal)
}

export function needsValue(op: string): boolean {
  return op === 'set' || op === 'set_if_empty' || numeric(op) || insert(op) || objectValue(op)
}

// An unchanged operation must round-trip exactly. On a switch only carry fields
// whose meaning is shared, including the optional value used in list expressions.
export function changeOperation(row: Assignment, op: string): Assignment {
  if (row.op === op) return row
  const from = String(row.op)
  const next: Assignment = { var: row.var, op }
  function keep(...keys: string[]) {
    for (const key of keys) if (row[key] !== undefined) next[key] = row[key]
  }
  keep('when')
  if (numeric(op) && numeric(from)) keep('min', 'max')
  if (insert(op) && insert(from)) keep('max_items')
  if (byCondition(op) && byCondition(from)) keep('match', 'value')
  if (op === 'upsert_by' || op === 'update_where') keep('update')
  if (needsValue(op)) {
    const value = row.value
    if (numeric(op)) next.value = accepts(value, 'number') ? value : 1
    else if (objectValue(op)) next.value = accepts(value, 'object') ? value : ''
    else next.value = value === undefined ? '' : value
  }
  return next
}

export function assignmentError(row: Assignment, locale: Locale): string {
  const t = translate(locale)
  const { op, value, min, max, max_items: limit } = row
  if (typeof row.var !== 'string' || !writePath.test(row.var))
    return t(
      'Укажите имя переменной, начиная с латинской буквы.',
      'Enter a variable name starting with a letter A–Z.',
    )
  if (typeof op !== 'string' || !assignmentOps.some((name) => name === op))
    return t('Выберите действие.', 'Choose an operation.')
  if (row.when !== undefined && !expression(row.when))
    return t(
      'Заполните условие изменения или уберите его.',
      'Enter a condition for this change or remove it.',
    )

  if (numeric(op)) {
    if (!accepts(value, 'number'))
      return t('Введите число или формулу.', 'Enter a number or formula.')
    if (
      (min !== undefined && !accepts(min, 'number')) ||
      (max !== undefined && !accepts(max, 'number'))
    )
      return t('Для границы укажите число или формулу.', 'Enter a number or formula for the bound.')
    if (typeof min === 'number' && typeof max === 'number' && min > max)
      return t('Минимум не может быть больше максимума.', 'The minimum cannot exceed the maximum.')
  }
  if (
    insert(op) &&
    limit !== undefined &&
    (typeof limit !== 'number' || !Number.isSafeInteger(limit) || limit < 1)
  )
    return t(
      'Лимит списка должен быть целым числом от 1.',
      'The list limit must be a positive integer.',
    )
  if (byCondition(op) && !expression(row.match))
    return t('Укажите условие отбора элементов.', 'Enter a condition to match items.')
  if (op === 'upsert_by') {
    if (typeof row.key !== 'string' || !row.key.trim())
      return t('Укажите поле для поиска элемента.', 'Enter the field to match items by.')
    const object = typeof value === 'string' ? readJSON(value) : undefined
    if (
      object &&
      typeof object === 'object' &&
      !Array.isArray(object) &&
      !Object.hasOwn(object, row.key)
    )
      return t(
        'В новом объекте нет поля для поиска. Проверьте его имя.',
        'The new object is missing the field to match. Check its name.',
      )
  }
  if (
    (op === 'update_where' || (op === 'upsert_by' && row.update !== undefined)) &&
    !expression(row.update)
  )
    return t('Заполните формулу обновления элемента.', 'Enter the formula for updating an item.')
  if (objectValue(op) && !accepts(value, 'object'))
    return t(
      'Укажите переменную или формулу, которая возвращает объект.',
      'Provide a variable or formula that returns an object.',
    )
  if (
    (needsValue(op) || value !== undefined) &&
    value !== null &&
    typeof value !== 'boolean' &&
    !Number.isFinite(value) &&
    !expression(value)
  )
    return t('Заполните значение.', 'Enter a value.')
  return ''
}
