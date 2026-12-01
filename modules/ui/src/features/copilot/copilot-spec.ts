export interface RequirementItem {
  id: string
  text: string
  source: 'owner' | 'proposal' | string
}

export interface ParsedPrd {
  title: string
  audience: string
  outcome: string
  requirements: RequirementItem[]
}

export interface ParsedWorkflow {
  title: string
  trigger: string
  outcome: string
  requirementIds: string[]
}

export interface ParsedValidation {
  issues: string[]
  questions: string[]
}

export interface ParsedSpecification {
  rawString: string | null
  prd: ParsedPrd | null
  workflows: ParsedWorkflow[]
}

export const STARTER_PROMPTS = [
  {
    title: 'Видеопоздравления от Деда Мороза',
    text: 'Хочу Telegram-бота для продажи персональных видеопоздравлений от Деда Мороза за 199 ₽: сбор имени и текста поздравления, проверка длины, оплата через ЮKassa, генерация аудио и видео и передача в поддержку по /support.',
  },
  {
    title: 'Запись клиентов в сервис / салон',
    text: 'Нужен бот для записи клиентов: уточняет услугу, подбирает свободный слот, собирает телефон, напоминает за 2 часа и умеет переносить запись.',
  },
  {
    title: 'Поддержка с эскалацией',
    text: 'Собери бота первой линии поддержки: отвечает по базе знаний, запрашивает номер заказа и переводит сложные или конфликтные обращения на живого оператора.',
  },
]

export function isRecord(value: unknown): value is Record<string, unknown> {
  return Boolean(value) && typeof value === 'object' && !Array.isArray(value)
}

export function parseSpecification(spec: unknown): ParsedSpecification {
  if (typeof spec === 'string') {
    return { rawString: spec, prd: null, workflows: [] }
  }
  if (!isRecord(spec)) {
    return { rawString: null, prd: null, workflows: [] }
  }

  let prd: ParsedPrd | null = null
  if (typeof spec.prd === 'string' && spec.prd.trim()) {
    return { rawString: spec.prd, prd: null, workflows: [] }
  }
  if (isRecord(spec.prd)) {
    const reqsRaw = Array.isArray(spec.prd.requirements) ? spec.prd.requirements : []
    const requirements: RequirementItem[] = reqsRaw
      .filter(isRecord)
      .map((r, i) => ({
        id: typeof r.id === 'string' ? r.id : `R-${i + 1}`,
        text: typeof r.text === 'string' ? r.text : JSON.stringify(r),
        source: typeof r.source === 'string' ? r.source : 'owner',
      }))

    prd = {
      title: typeof spec.prd.title === 'string' ? spec.prd.title : 'Спецификация сервиса',
      audience: typeof spec.prd.audience === 'string' ? spec.prd.audience : '',
      outcome: typeof spec.prd.outcome === 'string' ? spec.prd.outcome : '',
      requirements,
    }
  }

  const wfRaw = Array.isArray(spec.workflows) ? spec.workflows : []
  const workflows: ParsedWorkflow[] = wfRaw.filter(isRecord).map((wf, i) => ({
    title: typeof wf.title === 'string' ? wf.title : `Сценарий #${i + 1}`,
    trigger: typeof wf.trigger === 'string' ? wf.trigger : '',
    outcome: typeof wf.outcome === 'string' ? wf.outcome : '',
    requirementIds: Array.isArray(wf.requirement_ids)
      ? wf.requirement_ids.filter((id): id is string => typeof id === 'string')
      : [],
  }))

  return { rawString: null, prd, workflows }
}

export function parseValidation(
  validation: Record<string, unknown> | null,
): ParsedValidation | null {
  if (!validation) return null
  const rawIssues = Array.isArray(validation.specification_issues)
    ? validation.specification_issues
    : Array.isArray(validation.draft_issues)
      ? validation.draft_issues
      : []
  const rawQuestions = Array.isArray(validation.blocking_questions)
    ? validation.blocking_questions
    : []

  return {
    issues: rawIssues.filter((v): v is string => typeof v === 'string'),
    questions: rawQuestions.filter((v): v is string => typeof v === 'string'),
  }
}
