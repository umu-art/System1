import type { WorkflowBlockDto } from 's1-ui-api'
import type { Locale } from '@/studio/locale'
import {
  celPath,
  predicateProblem,
  staticPaths,
  templateParts,
  type ExpressionContext,
  type InputMode,
} from './syntax.ts'
import { metadata, object, resultFields, rows, writes } from './variables.ts'

export type ExpressionIssue = {
  blockId: string
  field: string
  message: string
  severity: 'error' | 'warning'
}

function writtenPaths(blocks: WorkflowBlockDto[]) {
  const paths = new Set<string>()
  for (const block of blocks) {
    for (const write of writes(block.type, metadata(block))) {
      if (!write.unset) paths.add(celPath(write.keys))
    }
  }
  return paths
}

// Local diagnostics only. Dynamic keys, component internals and execution-time values
// are deliberately left to the workflow validator and executor.
function inspector(blocks: WorkflowBlockDto[], locale: Locale, baseline?: WorkflowBlockDto[]) {
  const t = (ru: string, en: string) => (locale === 'ru' ? ru : en)
  const results = new Map(
    blocks.map((block) => [block.id, resultFields(block.type, metadata(block), locale)]),
  )
  const deleted = writtenPaths(baseline ?? [])
  if (deleted.size) for (const path of writtenPaths(blocks)) deleted.delete(path)

  function inspect(source: string, mode: InputMode | 'ref', context: ExpressionContext = 'value') {
    const messages = new Map<string, ExpressionIssue['severity']>()
    const error = (message: string) => messages.set(message, 'error')
    const warn = (message: string) => messages.set(message, 'warning')

    function checkPath(keys: string[]) {
      const [root, id, result, key] = keys
      if (root === 'steps' && id !== undefined) {
        if (!results.has(id)) {
          error(
            t(
              `Блок «${id}» не найден. Выберите другой источник.`,
              `Block “${id}” was not found. Choose another source.`,
            ),
          )
          return
        }
        const fields = results.get(id)
        if (!fields) return
        if (!fields.length) {
          warn(t(`Блок «${id}» не сохраняет результат.`, `Block “${id}” does not store a result.`))
        } else if (result && result !== 'result') {
          warn(
            t(
              `Проверьте путь к результату блока «${id}».`,
              `Check the result path for block “${id}”.`,
            ),
          )
        } else if (key && !fields.some((field) => field.keys[0] === key)) {
          warn(
            t(
              `У результата блока «${id}» нет поля «${key}».`,
              `The result of “${id}” has no field “${key}”.`,
            ),
          )
        }
      } else if (root === 'response' && context !== 'poll' && context !== 'httpFile') {
        warn(
          t(
            'response доступен в условиях опроса и при извлечении файлов.',
            'response is available in polling conditions and file extraction.',
          ),
        )
      } else if (
        (root === 'it' || root === 'value') &&
        context !== 'listItem' &&
        context !== 'listPredicate'
      ) {
        warn(
          t(
            `${root} доступно при обработке элемента списка.`,
            `${root} is only available inside a list operation.`,
          ),
        )
      } else if (root === 'event' && id && id !== 'text') {
        warn(
          t(
            'У события доступен только текст event.text.',
            'Only event.text is available on the event.',
          ),
        )
      } else if (deleted.size && (root === 'state' || root === 'input' || root === 'dialog')) {
        for (let i = 2; i <= keys.length; i++) {
          const path = celPath(keys.slice(0, i))
          if (deleted.has(path)) {
            warn(
              t(
                `Сценарий больше не записывает ${path}. Проверьте источник.`,
                `This workflow no longer writes ${path}. Check its source.`,
              ),
            )
            break
          }
        }
      }
    }

    function checkCEL(value: string) {
      const text = value.trim()
      if (!text) error(t('Введите выражение.', 'Enter an expression.'))
      else if ([...value].length > 8192)
        error(
          t('Сократите выражение до 8192 символов.', 'Shorten the expression to 8192 characters.'),
        )
      else {
        if (context === 'predicate' || context === 'listPredicate' || context === 'poll') {
          const problem = predicateProblem(value, locale)
          if (problem) error(problem)
        }
        for (const path of staticPaths(value)) checkPath(path)
      }
    }

    if (mode === 'ref') {
      // Legacy ref paths use <id>.result, even if the ID itself contains dots.
      const segments = source.split('.')
      if (['input', 'state', 'dialog', 'event'].includes(segments[0])) checkPath(segments)
      else {
        let index = segments.lastIndexOf('result')
        for (let i = index; i > 0; i--) {
          if (segments[i] === 'result' && results.has(segments.slice(0, i).join('.'))) {
            index = i
            break
          }
        }
        if (index > 0)
          checkPath(['steps', segments.slice(0, index).join('.'), ...segments.slice(index)])
      }
    } else if (mode === 'template') {
      for (const part of templateParts(source)) {
        if (!part.closed)
          error(t('Закройте выражение скобками }}.', 'Close the expression with }}.'))
        else checkCEL(source.slice(part.start, part.end))
      }
    } else checkCEL(source)

    return [...messages].map(([message, severity]) => ({ message, severity }))
  }
  return inspect
}

export function inspectField(
  blocks: WorkflowBlockDto[],
  locale: Locale,
  source: string,
  mode: InputMode,
  context: ExpressionContext,
) {
  if (mode === 'template' && !source.includes('{{')) return []
  return inspector(blocks, locale)(source, mode, context)
}

export function inspectExpressions(
  blocks: WorkflowBlockDto[],
  locale: Locale,
  baseline?: WorkflowBlockDto[],
): ExpressionIssue[] {
  const inspect = inspector(blocks, locale, baseline)
  const issues: ExpressionIssue[] = []
  for (const block of blocks) {
    const { id: blockId, type } = block
    const m = metadata(block)
    function check(
      field: string,
      value: unknown,
      context: ExpressionContext = 'value',
      mode: InputMode | 'ref' = 'expression',
    ) {
      if (typeof value !== 'string') return
      for (const issue of inspect(value, mode, context)) issues.push({ blockId, field, ...issue })
    }
    function ref(field: string, value: unknown) {
      check(field, object(value).ref, 'value', 'ref')
    }
    switch (type) {
      case 'send_message':
        if (m.syntaxVersion !== 1) check('text', m.text, 'value', 'template')
        ref('text', m.text)
        ref('media', m.media)
        ref('fileIds', m.fileIds)
        rows(m.fileIds).forEach((item, i) => ref(`fileIds[${i}]`, item))
        rows(m.buttons).forEach((item, i) => ref(`buttons[${i}].url`, item.url))
        break
      case 'set_value':
      case 'add_value':
        ref('value', m.value)
        break
      case 'wait_payment':
        ref('paymentId', m.paymentId)
        break
      case 'condition':
        rows(m.cases).forEach((item, i) => {
          check(`cases[${i}].expr`, item.expr, 'predicate')
          check(`cases[${i}].ref`, item.ref, 'value', 'ref')
        })
        break
      case 'set':
        check('expect', m.expect, 'predicate')
        rows(m.assign).forEach((item, i) => {
          for (const key of ['value', 'min', 'max', 'when', 'match', 'update']) {
            const context =
              key === 'match'
                ? 'listPredicate'
                : key === 'update'
                  ? 'listItem'
                  : key === 'when'
                    ? 'predicate'
                    : 'assignment'
            check(`assign[${i}].${key}`, item[key], context)
          }
        })
        break
      case 'http':
      case 'poll_http': {
        const poll = type === 'poll_http'
        const request = poll ? object(m.request) : m
        const prefix = poll ? 'request.' : ''
        if (poll) {
          check('success_when', m.success_when, 'poll')
          check('failure_when', m.failure_when, 'poll')
        }
        rows(object(request.response).files).forEach((file, i) =>
          check(`${prefix}response.files[${i}].source`, file.source, 'httpFile'),
        )
        for (const key of ['query', 'path_params', 'body', 'headers']) {
          const pending = [request[key]]
          while (pending.length) {
            const value = pending.pop()
            if (Array.isArray(value)) {
              for (const item of value) pending.push(item)
            } else if (value && typeof value === 'object') {
              const data = object(value)
              if ('$secret' in data) continue
              if ('$cel' in data) check(prefix + key, data.$cel)
              else for (const item of Object.values(data)) pending.push(item)
            }
          }
        }
        break
      }
      default:
        for (const [key, value] of Object.entries(object(m.args))) check('args.' + key, value)
    }
  }
  return issues
}
