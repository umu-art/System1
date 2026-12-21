import { useQuery, useQueryClient } from '@tanstack/react-query'
import { useId, useLayoutEffect, useRef, useState, type FormEvent } from 'react'
import { ResponseError, type HttpCredentialReference } from 's1-ui-api'
import { workflowsApi } from '@/studio/api'
import { useLocale } from '@/studio/locale'
import { Actions, Feedback, LoadError, statusCode, useWrite, type PanelProps } from './controls'
import { Icon } from '../Icon'
import {
  issueText,
  rejectedFields,
  validateApiKey,
  validateSecret,
  type KeyField,
  type KeyIssues,
} from './apiKeyValidation'
import s from './Settings.module.css'

type Editor = HttpCredentialReference | 'create' | null

class KeyRejected extends Error {
  readonly issues: KeyIssues

  constructor(issues: KeyIssues) {
    super()
    this.issues = issues
  }
}

function KeyInput({
  name,
  label,
  hint,
  placeholder,
  issue,
  focus,
}: {
  name: KeyField
  label: string
  hint: string
  placeholder: string
  issue: KeyIssues[KeyField]
  focus?: boolean
}) {
  const { t } = useLocale()
  const description = useId()
  return (
    <>
      <label className={s.field}>
        {label}
        <input
          name={name}
          type={name === 'secret' ? 'password' : name === 'origin' ? 'url' : 'text'}
          autoComplete={name === 'secret' ? 'new-password' : 'off'}
          autoCapitalize="none"
          spellCheck={false}
          autoFocus={focus}
          placeholder={placeholder}
          aria-describedby={description}
          aria-invalid={!!issue}
          required
        />
      </label>
      {issue ? (
        <p id={description} className={s.error} role="alert">
          {t(issueText[issue][0], issueText[issue][1])}
        </p>
      ) : (
        <p id={description} className={s.note}>
          {hint}
        </p>
      )}
    </>
  )
}

export function ApiKeys({ serviceId, busy, setBusy }: PanelProps) {
  const { t } = useLocale()
  const client = useQueryClient()
  const [editor, setEditor] = useState<Editor>(null)
  const write = useWrite(setBusy)
  const [issues, setIssues] = useState<KeyIssues>({})
  const formRef = useRef<HTMLFormElement>(null)
  const focusInvalid = useRef(false)
  // A disabled fieldset cannot receive focus while the request is in flight.
  useLayoutEffect(() => {
    if (busy || !focusInvalid.current) return
    focusInvalid.current = false
    formRef.current?.querySelector<HTMLInputElement>('input[aria-invalid="true"]')?.focus()
  }, [busy, issues])

  function report(next: KeyIssues) {
    focusInvalid.current = true
    setIssues(next)
  }

  function clearIssue(field: KeyField) {
    write.setError('')
    const duplicate = field === 'origin' && issues.name === 'duplicate'
    const rejectedPair = field === 'name' && issues.secret === 'rejectedPair'
    if (!issues[field] && !duplicate && !rejectedPair) return
    const next = { ...issues }
    delete next[field]
    if (duplicate) delete next.name
    if (rejectedPair) delete next.secret
    setIssues(next)
  }

  const queryKey = ['studio', 'http-credentials', serviceId]
  const keys = useQuery({
    queryKey,
    retry: false,
    queryFn: ({ signal }) => workflowsApi.listHttpCredentials({ serviceId }, { signal }),
  })

  function edit(next: Editor) {
    write.clear()
    setIssues({})
    setEditor(next)
  }

  function unavailable(code?: number) {
    if (code === 401) return t('Войдите в аккаунт ещё раз.', 'Sign in again to continue.')
    if (code === 403 || code === 404)
      return t(
        'Ключи доступны только владельцу сервиса.',
        'Only the service owner can manage API keys.',
      )
    if (code === 503)
      return t('Хранилище ключей временно недоступно.', 'The key store is temporarily unavailable.')
    return ''
  }

  function save(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (!editor || busy) return
    const form = new FormData(event.currentTarget)
    const create = editor === 'create'
    const secret = String(form.get('secret') ?? '')
    const {
      origin,
      name,
      issues: invalidFields,
    } = create
      ? validateApiKey(String(form.get('origin') ?? ''), String(form.get('name') ?? ''), secret)
      : { ...editor, issues: validateSecret(secret) }
    write.clear()
    if (Object.keys(invalidFields).length) {
      report(invalidFields)
      return
    }

    void write.submit(
      async () => {
        // The API upserts by origin and name. Recheck the list before adding a new key.
        if (create) {
          const current = await keys.refetch({ throwOnError: true })
          if (current.data?.some((item) => item.origin === origin && item.name === name))
            throw new KeyRejected({ name: 'duplicate' })
        }
        try {
          await workflowsApi.saveHttpCredentials({
            serviceId,
            httpCredentialSettings: { origin, values: { [name]: secret } },
          })
        } catch (error) {
          if (error instanceof ResponseError && error.response.status === 400) {
            const body: unknown = await error.response.json().catch(() => null)
            const invalid = rejectedFields(body, !create)
            if (invalid) throw new KeyRejected(invalid)
          }
          throw error
        }
        setEditor(null)
        await client.invalidateQueries({ queryKey })
      },
      create ? t('Ключ добавлен', 'API key added') : t('Ключ заменён', 'API key replaced'),
      (code, cause) => {
        if (cause instanceof KeyRejected) {
          report(cause.issues)
          return ''
        }
        if (code === 400)
          return t(
            'Сервер отклонил запрос и не указал, какое поле исправить. Данные остались в форме.',
            'The server rejected the request without identifying a field. Your entries are still in the form.',
          )
        return (
          unavailable(code) ||
          t(
            'Не удалось подтвердить сохранение ключа. Проверьте подключение.',
            'Could not confirm that the key was saved. Check your connection.',
          )
        )
      },
    )
  }

  function form(replacing: boolean) {
    return (
      <form
        className={s.form}
        ref={formRef}
        noValidate
        onSubmit={save}
        autoComplete="off"
        onInput={(event) => {
          if (!(event.target instanceof HTMLInputElement)) return
          const field = event.target.name
          if (field === 'origin' || field === 'name' || field === 'secret') clearIssue(field)
        }}
        onKeyDown={(event) => {
          if (!busy && event.key === 'Escape') edit(null)
        }}
      >
        <fieldset disabled={busy}>
          {!replacing && (
            <>
              <h3>{t('Новый ключ', 'New key')}</h3>
              <KeyInput
                name="origin"
                label={t('Адрес API', 'API address')}
                issue={issues.origin}
                placeholder="https://api.example.com"
                focus
                hint={t(
                  'Из адреса API оставьте только https://, домен и порт, если он указан.',
                  'Use only https://, the API host and the port if specified.',
                )}
              />
              <KeyInput
                name="name"
                label={t('Имя ключа', 'Key name')}
                issue={issues.name}
                placeholder="api_key"
                hint={t(
                  'Имя для сценариев, до 64 символов. Начните с буквы a–z, дальше допустимы также цифры, дефис и подчёркивание.',
                  'Use up to 64 characters. Start with a–z, then use lowercase letters, digits, hyphens or underscores.',
                )}
              />
            </>
          )}
          <KeyInput
            name="secret"
            issue={issues.secret}
            focus={replacing}
            label={replacing ? t('Новый ключ API', 'New API key') : t('Ключ API', 'API key')}
            placeholder={t('Вставьте ключ', 'Paste the key')}
            hint={
              replacing
                ? t(
                    'При следующем запросе все сценарии сервиса, которые используют этот ключ, получат новое значение.',
                    'All workflows in this service that use this key will use the new value on their next request.',
                  )
                : t(
                    'Скопируйте ключ из внешнего сервиса. После сохранения посмотреть его в System1 нельзя.',
                    'Copy the key from the external service. You cannot view its value in System1 after saving.',
                  )
            }
          />
          {write.error && (
            <p className={s.error} role="alert">
              {write.error}
            </p>
          )}
          <Actions busy={busy} onCancel={() => edit(null)}>
            {replacing ? t('Заменить ключ', 'Replace key') : t('Добавить ключ', 'Add key')}
          </Actions>
        </fieldset>
      </form>
    )
  }

  return (
    <>
      <div className={s.heading}>
        <h2 tabIndex={-1}>{t('Ключи API', 'API keys')}</h2>
        {editor !== 'create' && keys.isSuccess && (
          <button
            type="button"
            className={s.primary}
            disabled={busy}
            onClick={() => edit('create')}
          >
            <Icon name="plus" size={16} />
            {t('Добавить ключ', 'Add key')}
          </button>
        )}
      </div>
      <Feedback message={write.notice} />
      {keys.isPending && (
        <p className={s.empty} role="status">
          {t('Загрузка ключей…', 'Loading keys…')}
        </p>
      )}
      {keys.isError && (
        <LoadError onRetry={() => void keys.refetch()}>
          {unavailable(statusCode(keys.error)) ||
            t('Не удалось загрузить список ключей.', 'Could not load API keys.')}
        </LoadError>
      )}
      {editor === 'create' && form(false)}
      {keys.isSuccess && !keys.data.length && !editor && (
        <p className={s.empty}>
          {t(
            'Добавьте ключ, чтобы обращаться к внешнему сервису из сценария.',
            'Add a key to call an external service from a workflow.',
          )}
        </p>
      )}
      {!!keys.data?.length && (
        <div className={s.list}>
          {keys.data.map((item) => {
            const open =
              editor !== 'create' && editor?.origin === item.origin && editor.name === item.name
            return (
              <div key={item.origin + '/' + item.name}>
                <div className={s.row}>
                  <span className={s.icon}>
                    <Icon name="stKey" size={19} />
                  </span>
                  <div className={s.details}>
                    <h3>{item.name}</h3>
                    <p className={s.note}>{item.origin}</p>
                  </div>
                  <button
                    type="button"
                    className={s.secondary}
                    aria-expanded={open}
                    disabled={busy}
                    onClick={() => edit(open ? null : item)}
                  >
                    {open ? t('Свернуть', 'Collapse') : t('Настроить', 'Manage')}
                  </button>
                </div>
                {open && form(true)}
              </div>
            )
          })}
        </div>
      )}
    </>
  )
}
