import { useQuery, useQueryClient } from '@tanstack/react-query'
import { KeyRound, Plus } from 'lucide-react'
import { useContext, useId, useLayoutEffect, useRef, useState, type FormEvent } from 'react'
import { createPortal } from 'react-dom'
import { ResponseError, type HttpCredentialReference } from 's1-ui-api'
import { workflowsApi } from '@/studio/api'
import { useLocale } from '@/studio/locale'
import { Select } from '@/studio/Select'
import { issueText, rejectedFields, type KeyIssues } from '@/studio/settings/apiKeyValidation'
import { SettingsInput, statusCode } from '@/studio/settings/controls'
import { createCredential, credentialNames, listCredentials } from './credentials'
import { BlockContext } from './fields'
import { requestOrigin } from './web'
import s from './Blocks.module.css'
import css from './CredentialField.module.css'

type Props = { url: string; value: string; onChange: (name: string) => void }

export function CredentialField({ url, value, onChange }: Props) {
  const { t } = useLocale()
  const serviceId = useContext(BlockContext)?.serviceId ?? ''
  const origin = requestOrigin(url)
  const [creating, setCreating] = useState(false)
  const queryKey = ['studio', 'http-credentials', serviceId]
  const client = useQueryClient()
  const keys = useQuery({
    queryKey,
    enabled: !!serviceId && !!origin,
    retry: false,
    queryFn: ({ signal }) => listCredentials(workflowsApi, serviceId, signal),
    select: (items) => credentialNames(items, origin),
  })
  const names = keys.data ?? []
  const missing = !!value && !names.includes(value)
  const ready = !!origin && !!serviceId && keys.isSuccess
  const label = t('Секрет', 'Secret')
  const denied = [403, 404].includes(statusCode(keys.error) ?? 0)
  const placeholder = !origin
    ? t('Сначала укажите HTTPS-адрес', 'Enter an HTTPS URL first')
    : keys.isPending
      ? t('Загрузка…', 'Loading…')
      : keys.isError
        ? t('Список недоступен', 'List unavailable')
        : names.length
          ? t('Выберите секрет', 'Choose a secret')
          : t('Секретов пока нет', 'No secrets yet')

  return (
    <div className={s.field}>
      <span>{origin ? label + ' · ' + new URL(origin).host : label}</span>
      <div className={css.picker}>
        <Select
          aria-label={label}
          placeholder={placeholder}
          value={value}
          disabled={!ready || !names.length}
          onValueChange={onChange}
        >
          {missing && (
            <option value={value} disabled>
              {value}
            </option>
          )}
          {names.map((name) => (
            <option key={name} value={name}>
              {name}
            </option>
          ))}
        </Select>
        <button type="button" disabled={!ready} onClick={() => setCreating(true)}>
          <Plus size={15} aria-hidden />
          {t('Создать', 'Create')}
        </button>
      </div>
      {origin && keys.isError ? (
        <div className={s.row}>
          <p role="alert" className={s.error}>
            {denied
              ? t(
                  'Секреты доступны только владельцу сервиса.',
                  'Only the service owner can manage secrets.',
                )
              : t('Не удалось загрузить секреты.', 'Could not load secrets.')}
          </p>
          {!denied && (
            <button type="button" className={s.add} onClick={() => void keys.refetch()}>
              {t('Повторить', 'Retry')}
            </button>
          )}
        </div>
      ) : ready && missing ? (
        <p role="alert" className={s.error}>
          {t('Для этого адреса нет такого секрета.', 'This secret is missing for this address.')}
        </p>
      ) : null}
      {creating && origin && (
        <NewCredential
          key={serviceId + origin}
          serviceId={serviceId}
          origin={origin}
          close={() => setCreating(false)}
          refresh={() => void client.invalidateQueries({ queryKey })}
          onCreated={(name) => {
            client.setQueryData<HttpCredentialReference[]>(queryKey, (items = []) =>
              items.some((key) => key.origin === origin && key.name === name)
                ? items
                : [...items, { origin, name }],
            )
            setCreating(false)
            onChange(name)
          }}
        />
      )}
    </div>
  )
}

function NewCredential({
  serviceId,
  origin,
  close,
  refresh,
  onCreated,
}: {
  serviceId: string
  origin: string
  close: () => void
  refresh: () => void
  onCreated: (name: string) => void
}) {
  const { t } = useLocale()
  const id = useId()
  const ref = useRef<HTMLDialogElement>(null)
  const pending = useRef<AbortController | null>(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  useLayoutEffect(() => {
    const dialog = ref.current!
    dialog.showModal()
    return () => {
      pending.current?.abort()
      dialog.close()
    }
  }, [])

  function report(issues: KeyIssues) {
    const issue = issues.origin ?? issues.name ?? issues.secret
    if (issue === 'duplicate') {
      refresh()
      setError(
        t(
          'Такой секрет уже есть. Выберите его в списке или укажите другое имя.',
          'This secret already exists. Choose it from the list or use a different name.',
        ),
      )
    } else if (issue) setError(t(issueText[issue][0], issueText[issue][1]))
  }

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    event.stopPropagation()
    if (pending.current) return
    const form = new FormData(event.currentTarget)
    const controller = new AbortController()
    pending.current = controller
    setBusy(true)
    setError('')
    try {
      const result = await createCredential(
        workflowsApi,
        serviceId,
        origin,
        form,
        controller.signal,
      )
      if (controller.signal.aborted) return
      if (!result.ok) return report(result.issues)
      onCreated(result.name)
      refresh()
    } catch (error) {
      if (controller.signal.aborted) return
      if (error instanceof ResponseError && error.response.status === 400) {
        const fields = rejectedFields(await error.response.json().catch(() => null), false)
        if (fields) return report(fields)
      }
      setError(
        t(
          'Не удалось создать секрет. Попробуйте ещё раз.',
          'Could not create the secret. Try again.',
        ),
      )
    } finally {
      pending.current = null
      setBusy(false)
    }
  }

  return createPortal(
    <dialog
      ref={ref}
      className={css.dialog}
      aria-labelledby={id}
      onKeyDown={(event) => event.stopPropagation()}
      onCancel={(event) => {
        event.preventDefault()
        if (!busy) close()
      }}
      onClick={(event) => {
        event.stopPropagation()
        if (event.target === event.currentTarget && !busy) close()
      }}
    >
      <form
        className={s.form}
        onSubmit={submit}
        onInput={() => setError('')}
        noValidate
        autoComplete="off"
      >
        <header>
          <h2 id={id}>
            <KeyRound size={18} aria-hidden />
            {t('Новый секрет', 'New secret')}
          </h2>
          <p>{origin}</p>
        </header>
        <label className={s.field}>
          <span>{t('Имя в сценарии', 'Name in the workflow')}</span>
          <SettingsInput name="name" placeholder="api_key" autoFocus disabled={busy} required />
        </label>
        <label className={s.field}>
          <span>{t('Значение', 'Value')}</span>
          <SettingsInput name="secret" disabled={busy} required />
        </label>
        <p className={s.note}>
          {t(
            'Секрет сразу сохранится в настройках сервиса, даже если вы отмените изменения блока.',
            'The secret is saved to service settings immediately, even if you discard the block changes.',
          )}
        </p>
        {error && (
          <p role="alert" className={s.error}>
            {error}
          </p>
        )}
        <div className={s.actions}>
          <button type="button" disabled={busy} onClick={close}>
            {t('Отмена', 'Cancel')}
          </button>
          <button type="submit" className={s.primary} disabled={busy}>
            {busy ? t('Создаём…', 'Creating…') : t('Создать и выбрать', 'Create and select')}
          </button>
        </div>
      </form>
    </dialog>,
    document.body,
  )
}
