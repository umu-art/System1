import type { WorkflowBlockDto } from 's1-ui-api'
import type { ParsedBlockSchema, ParsedSchemaField } from './schema-parser'

export interface BlockExampleBundle {
  block: WorkflowBlockDto
  parsedMetadata: Record<string, unknown>
  isFallback: boolean
}

export interface BlockResultField {
  path: string
  type: string
  description: string
}

export interface BlockOutputDoc {
  summary: string
  fields: BlockResultField[]
}

const KNOWN_EXAMPLES: Record<
  string,
  { id: string; metadata: Record<string, unknown> }
> = {
  command: {
    id: 'voice.start',
    metadata: {
      command: '/voice',
      scope: 'entry',
      next: 'voice.prompt',
    },
  },
  wait_message: {
    id: 'voice.wait_text',
    metadata: {
      scope: 'run',
      priority: 10,
      resetAfterReceive: true,
      saveAs: 'text',
      next: 'voice.check_length',
    },
  },
  wait_payment: {
    id: 'billing.wait_payment',
    metadata: {
      paymentId: { ref: 'billing.invoice.result.paymentId' },
      onSucceeded: 'billing.paid',
      onCanceled: 'billing.canceled',
    },
  },
  send_message: {
    id: 'menu.welcome',
    metadata: {
      text: 'Привет! Выберите действие ниже.',
      buttons: [
        { text: 'Озвучить текст', command: '/voice' },
        { text: 'Документация', url: 'https://example.com/docs' },
      ],
      next: 'menu.wait',
    },
  },
  set_value: {
    id: 'flow.save_draft',
    metadata: {
      ref: 'state.draft_prompt',
      value: { ref: 'event.text' },
      next: 'flow.confirm',
    },
  },
  add_value: {
    id: 'flow.inc_attempts',
    metadata: {
      ref: 'state.attempts',
      value: 1,
      next: 'flow.check_limit',
    },
  },
  condition: {
    id: 'voice.check_length',
    metadata: {
      cases: [
        {
          predicate: 'lt',
          ref: 'input.text',
          transform: 'length',
          value: 5,
          next: 'voice.retry',
        },
        {
          predicate: 'gt',
          ref: 'state.attempts',
          value: 3,
          next: 'flow.limit_reached',
        },
      ],
      default: 'voice.generate',
    },
  },
  create_invoice: {
    id: 'billing.invoice',
    metadata: {
      shopId: '123456',
      secretKey: '<YUKASSA_SECRET_KEY>',
      amount: {
        value: '490.00',
        currency: 'RUB',
      },
      returnUrl: 'https://example.com/payments/return',
      description: 'Доступ к сценарию на 1 месяц',
      next: 'billing.wait_payment',
      onError: 'billing.invoice_failed',
    },
  },
  generate_audio: {
    id: 'voice.generate',
    metadata: {
      model: 'tts-example',
      token: '<MODEL_TOKEN>',
      input: [
        {
          type: 'text',
          value: { ref: 'voice.wait_text.result.text' },
        },
      ],
      next: 'voice.deliver',
      onError: 'voice.failed',
    },
  },
  generate_video: {
    id: 'video.generate',
    metadata: {
      model: 'video-gen-v1',
      token: '<MODEL_TOKEN>',
      input: [
        {
          type: 'text',
          value: { ref: 'input.prompt' },
        },
        {
          type: 'img',
          value: 'https://example.com/assets/reference.png',
        },
      ],
      next: 'video.deliver',
      onError: 'video.failed',
    },
  },
}

export const BLOCK_OUTPUT_DOCS: Record<string, BlockOutputDoc> = {
  command: {
    summary: 'Блок-триггер не формирует собственный объект result; передаёт управление в next.',
    fields: [],
  },
  wait_message: {
    summary: 'Сохраняет принятое входящее сообщение пользователя в result и опционально в input.<saveAs>.',
    fields: [
      {
        path: 'result.text',
        type: 'string',
        description: 'Текст полученного сообщения пользователя.',
      },
    ],
  },
  wait_payment: {
    summary: 'Фиксирует финальный статус платежа и выбирает ветку onSucceeded или onCanceled.',
    fields: [
      {
        path: 'result.paymentId',
        type: 'string',
        description: 'Идентификатор отслеживаемого платежа.',
      },
      {
        path: 'result.status',
        type: 'string',
        description: 'Итоговый статус платежа (например, succeeded / canceled).',
      },
      {
        path: 'result.amount',
        type: '{ value, currency }',
        description: 'Сумма платежа, если счёт создавался в этом запуске.',
      },
    ],
  },
  send_message: {
    summary: 'Отправляет сообщение пользователю; не создаёт структурированный result.',
    fields: [],
  },
  set_value: {
    summary: 'Записывает вычисленное значение в input.<name> или state.<name> без отдельного result.',
    fields: [],
  },
  add_value: {
    summary: 'Увеличивает числовую переменную в input.<name> или state.<name> без отдельного result.',
    fields: [],
  },
  condition: {
    summary: 'Вычисляет ветвления и переходит в next первого совпавшего case либо в default.',
    fields: [],
  },
  create_invoice: {
    summary: 'Создаёт платёж в провайдере и сохраняет данные счёта в result.',
    fields: [
      {
        path: 'result.paymentId',
        type: 'string',
        description: 'Идентификатор платежа для передачи в wait_payment.',
      },
      {
        path: 'result.paymentUrl',
        type: 'string',
        description: 'URL страницы оплаты (можно передать в кнопку url через { ref }).',
      },
      {
        path: 'result.amount',
        type: '{ value, currency }',
        description: 'Сумма и валюта выставленного счёта.',
      },
    ],
  },
  generate_audio: {
    summary: 'Возвращает сгенерированный аудио-ассет; результат можно передать в send_message.media.',
    fields: [
      {
        path: 'result.assetId',
        type: 'string',
        description: 'Идентификатор созданного медиа-ассета.',
      },
      {
        path: 'result.kind',
        type: '"audio"',
        description: 'Тип медиа-объекта для доставки в канал.',
      },
      {
        path: 'result.mimeType',
        type: 'string',
        description: 'MIME-тип сгенерированного аудио.',
      },
    ],
  },
  generate_video: {
    summary: 'Возвращает сгенерированный видео-ассет; результат можно передать в send_message.media.',
    fields: [
      {
        path: 'result.assetId',
        type: 'string',
        description: 'Идентификатор созданного видео-ассета.',
      },
      {
        path: 'result.kind',
        type: '"video"',
        description: 'Тип медиа-объекта для доставки в канал.',
      },
      {
        path: 'result.mimeType',
        type: 'string',
        description: 'MIME-тип сгенерированного видео.',
      },
    ],
  },
}

function synthesizeFieldValue(field: ParsedSchemaField): unknown {
  if (field.hasDefault) return field.defaultValue
  if (field.constValue !== undefined) return field.constValue
  if (field.enumValues && field.enumValues.length > 0) return field.enumValues[0]
  if (field.isTransitionPort) return `step.${field.name}_target`
  if (field.writeOnly) return `<${field.name.toUpperCase()}>`

  const primaryType = field.types[0]
  switch (primaryType) {
    case 'boolean':
      return true
    case 'integer':
    case 'number':
      return field.minimum ?? 1
    case 'array':
      return field.children
        ? [
            Object.fromEntries(
              field.children
                .filter((c) => c.required)
                .map((c) => [c.name, synthesizeFieldValue(c)]),
            ),
          ]
        : []
    case 'object':
      return field.children
        ? Object.fromEntries(
            field.children
              .filter((c) => c.required)
              .map((c) => [c.name, synthesizeFieldValue(c)]),
          )
        : field.acceptsRef
          ? { ref: 'input.value' }
          : {}
    default:
      return `<${field.name}>`
  }
}

export function buildBlockExample(
  type: string,
  parsedSchema: ParsedBlockSchema,
): BlockExampleBundle {
  const known = KNOWN_EXAMPLES[type]
  if (known) {
    return {
      block: {
        id: known.id,
        type,
        metadata: JSON.stringify(known.metadata),
      },
      parsedMetadata: known.metadata,
      isFallback: false,
    }
  }

  const fallbackMeta: Record<string, unknown> = {}
  for (const field of parsedSchema.fields) {
    if (field.required || field.isTransitionPort) {
      fallbackMeta[field.name] = synthesizeFieldValue(field)
    }
  }

  return {
    block: {
      id: `step.${type}`,
      type,
      metadata: JSON.stringify(fallbackMeta),
    },
    parsedMetadata: fallbackMeta,
    isFallback: true,
  }
}
