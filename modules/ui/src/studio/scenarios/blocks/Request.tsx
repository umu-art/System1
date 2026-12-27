import { CredentialField } from './CredentialField'
import { useConfirm } from '../../Confirm'
import { useLocale } from '@/studio/locale'
import { Add, Controls, Destination, Expression, Field, Select, Toggle } from './fields'
import {
  switchBody,
  fileKinds,
  methods,
  pathKeys,
  unsafeRetry,
  type FileKind,
  type Parameter,
  type Request,
  type WebDraft,
} from './web'
import s from './Blocks.module.css'

type Editor = {
  request: Request
  blockId: string
  change: (patch: Partial<Request>) => void
  poll?: boolean
}

function Parameters({ request, blockId, change, body }: Editor & { body: boolean }) {
  const { t } = useLocale()
  const { params } = request
  const labels = {
    path_params: t('Сегмент пути', 'Path segment'),
    query: t('Параметр URL', 'Query parameter'),
    headers: t('Заголовок', 'Header'),
    body: t('Поле', 'Field'),
  }
  const missing = pathKeys(request.url).filter(
    (key) => !params.some((p) => p.group === 'path_params' && p.name === key),
  )
  const add = (group: Parameter['group'], name = '') =>
    change({
      params: [
        ...params,
        { group, name, mode: group === 'path_params' ? 'cel' : 'text', value: '', prefix: '' },
      ],
    })
  return (
    <div className={s.stack}>
      {params.map((row, i) => {
        if ((row.group === 'body') !== body) return null
        const label = labels[row.group]
        const update = (patch: Partial<Parameter>) =>
          change({ params: params.with(i, { ...row, ...patch }) })
        const jsonObject = row.group === 'body' && request.body === 'json'
        return (
          <div className={s.card} key={i}>
            <div className={s.row}>
              <strong>{label}</strong>
              <Controls
                label={label}
                remove={() => change({ params: params.filter((p) => p !== row) })}
              />
            </div>
            <div className={s.pair}>
              <Field
                label={t('Имя', 'Name')}
                value={row.name}
                onChange={(name) => update({ name })}
              />
              <Select
                label={t('Значение', 'Value')}
                value={row.mode}
                onChange={(mode) => {
                  update({ mode: mode as Parameter['mode'], value: '', prefix: '' })
                }}
              >
                <option value="text">{t('Текст', 'Text')}</option>
                <option value="cel">{t('Переменная или формула', 'Variable or formula')}</option>
                {row.group !== 'path_params' && (
                  <option value="secret">{t('Секрет', 'Secret')}</option>
                )}
                {(row.group === 'body' || row.group === 'query') && (
                  <option value="json">
                    {jsonObject ? 'JSON' : t('Число или да/нет', 'Number or boolean')}
                  </option>
                )}
              </Select>
            </div>
            {row.mode === 'cel' ? (
              <Expression
                label={t('Источник значения', 'Value source')}
                mode="expression"
                value={row.value}
                onChange={(value) => update({ value })}
                blockId={blockId}
              />
            ) : row.mode === 'secret' ? (
              <>
                <CredentialField
                  url={request.url}
                  value={row.value}
                  onChange={(value) => update({ value })}
                />
                <Field
                  label={t('Префикс, включая пробелы', 'Prefix, including spaces')}
                  value={row.prefix}
                  onChange={(prefix) => update({ prefix })}
                />
                {row.group === 'query' && (
                  <p className={s.note}>
                    {t(
                      'Параметры URL могут попасть в журналы получателя.',
                      'The recipient may log URL parameters.',
                    )}
                  </p>
                )}
              </>
            ) : (
              <Field
                label={row.mode === 'json' ? 'JSON' : t('Текст', 'Text')}
                value={row.value}
                onChange={(value) => update({ value })}
                multiline={jsonObject && row.mode === 'json'}
              />
            )}
          </div>
        )
      })}
      {body ? (
        <Add onClick={() => add('body')}>{t('Поле', 'Field')}</Add>
      ) : (
        <>
          {missing.map((name) => (
            <Add key={name} onClick={() => add('path_params', name)}>
              {t('Подставить', 'Bind')} {'{' + name + '}'}
            </Add>
          ))}
          <div className={s.wrap}>
            <Add onClick={() => add('query')}>{t('Параметр URL', 'Query parameter')}</Add>
            <Add onClick={() => add('headers')}>{t('Заголовок', 'Header')}</Add>
          </div>
        </>
      )}
    </div>
  )
}

function FileOptions({
  kind,
  name,
  change,
}: {
  kind?: FileKind
  name: string
  change: (p: { kind?: FileKind; name?: string }) => void
}) {
  const { t } = useLocale()
  const labels = {
    document: t('Документ', 'Document'),
    video: t('Видео', 'Video'),
    audio: t('Аудио', 'Audio'),
    photo: t('Фото', 'Photo'),
  }
  return (
    <div className={s.pair}>
      <Select
        label={t('Вид файла', 'File type')}
        value={kind ?? 'document'}
        onChange={(kind) => change({ kind: kind as FileKind })}
      >
        {fileKinds.map((k) => (
          <option value={k} key={k}>
            {labels[k]}
          </option>
        ))}
      </Select>
      <Field
        label={t('Имя файла', 'File name')}
        value={name}
        onChange={(name) => change({ name })}
        maxLength={255}
      />
    </div>
  )
}

function Response({ request: r, blockId, change, poll }: Editor) {
  const { t } = useLocale()
  return (
    <div className={s.stack}>
      <Select
        label={t('Что вернёт API', 'API response')}
        value={r.response}
        onChange={(value) => change({ response: value as Request['response'] })}
      >
        <option value="json">JSON</option>
        <option value="text">{t('Текст', 'Text')}</option>
        {!poll && <option value="file">{t('Файл', 'File')}</option>}
      </Select>
      {r.response === 'file' && <FileOptions kind={r.kind} name={r.name} change={change} />}
      {r.response === 'json' &&
        r.files.map((file, i) => {
          const label = t('Файл ', 'File ') + (i + 1)
          const update = (patch: Partial<typeof file>) =>
            change({ files: r.files.with(i, { ...file, ...patch }) })
          return (
            <div className={s.card} key={i}>
              <div className={s.row}>
                <strong>{label}</strong>
                <Controls
                  label={label}
                  remove={() => change({ files: r.files.filter((f) => f !== file) })}
                />
              </div>
              <Expression
                mode="expression"
                context="httpFile"
                blockId={blockId}
                label={t('Источник в ответе', 'Source in response')}
                value={file.source}
                onChange={(source) => update({ source })}
              />
              <Select
                label={t('Кодировка', 'Encoding')}
                value={file.encoding ?? 'url'}
                onChange={(value) => update({ encoding: value as 'url' | 'base64' })}
              >
                <option value="url">{t('HTTPS-ссылка', 'HTTPS URL')}</option>
                <option value="base64">Base64</option>
              </Select>
              {file.encoding === 'base64' && (
                <Field
                  label={t('MIME-тип', 'MIME type')}
                  value={file.mimeType}
                  onChange={(mimeType) => update({ mimeType })}
                  maxLength={255}
                />
              )}
              <FileOptions kind={file.kind} name={file.name} change={update} />
            </div>
          )
        })}
      {r.response === 'json' && r.files.length < 10 && (
        <Add
          onClick={() => change({ files: [...r.files, { source: '', name: '', mimeType: '' }] })}
        >
          {t('Извлечь файл из JSON', 'Extract a file from JSON')}
        </Add>
      )}
      {(r.response === 'file' || (r.response === 'json' && r.files.length > 0)) && (
        <p className={s.note}>
          {t(
            'Чтобы отправить файл клиенту, прикрепите результат этого запроса в следующем сообщении.',
            'To send the file to the customer, attach the result of this request in a subsequent message.',
          )}
        </p>
      )}
    </div>
  )
}

function RequestFields(props: Editor) {
  const [ask, confirmation] = useConfirm()
  const { t } = useLocale()
  const { request: r, change, poll } = props
  return (
    <>
      {confirmation}
      <div className={poll ? s.stack : s.endpoint}>
        {!poll && (
          <Select
            label={t('Метод', 'Method')}
            value={r.method}
            onChange={(method) => change({ method: method as Request['method'] })}
          >
            {methods.map((method) => (
              <option key={method}>{method}</option>
            ))}
          </Select>
        )}
        <Field
          label={poll ? t('Адрес для проверки · GET', 'Status URL · GET') : t('Адрес', 'URL')}
          value={r.url}
          inputMode="url"
          placeholder="https://"
          onChange={(url) => change({ url })}
        />
      </div>
      <p className={s.note}>
        {t(
          'Для подстановки в путь используйте /{имя}. Ключи передавайте ссылкой на секрет сервиса.',
          'Use /{name} for a path parameter. Reference service secrets for credentials.',
        )}
      </p>
      <Parameters {...props} body={false} />
      {!poll && (
        <>
          <Select
            label={t('Тело запроса', 'Request body')}
            value={r.body}
            onChange={(value) => {
              const body = value as Request['body']
              const converted = switchBody(r, body)
              if (converted) change(converted)
              else
                ask({
                  title: t('Сменить формат?', 'Change format?'),
                  description: t(
                    'В новом формате данные тела запроса не сохранятся.',
                    'This will clear the current request body.',
                  ),
                  action: t('Очистить и сменить', 'Clear and switch'),
                  proceed: () =>
                    change({ body, params: r.params.filter((p) => p.group !== 'body'), raw: '' }),
                })
            }}
          >
            <option value="none">{t('Без тела', 'No body')}</option>
            <option value="json">{t('Поля JSON', 'JSON fields')}</option>
            <option value="form">{t('Форма', 'Form')}</option>
            <option value="raw">{t('Произвольный JSON', 'Custom JSON')}</option>
          </Select>
          {r.body === 'raw' && (
            <Field label="JSON" multiline value={r.raw} onChange={(raw) => change({ raw })} />
          )}
          {(r.body === 'json' || r.body === 'form') && <Parameters {...props} body />}
        </>
      )}
      <Response {...props} />
      <Field
        label={t('Тайм-аут запроса, мс', 'Request timeout, ms')}
        inputMode="numeric"
        placeholder="10000"
        value={r.timeout}
        onChange={(timeout) => change({ timeout })}
      />
    </>
  )
}

export function WebRequest({
  value: d,
  change,
}: {
  value: WebDraft
  change: (next: WebDraft) => void
}) {
  const { t } = useLocale()
  const { retry, poll } = d
  const updateRetry = (patch: Partial<typeof retry>) =>
    change({ ...d, retry: { ...retry, ...patch } })
  const updatePoll = (patch: Partial<typeof poll>) => change({ ...d, poll: { ...poll, ...patch } })
  return (
    <>
      <RequestFields
        request={d.request}
        blockId={d.id}
        change={(patch) => {
          const recheck = !!patch.method || patch.url !== undefined
          change({
            ...d,
            request: { ...d.request, ...patch },
            retry: recheck ? { ...retry, allow: false } : retry,
          })
        }}
      />
      <section className={s.section}>
        <Toggle
          checked={Number(retry.attempts) > 1}
          onChange={(enabled) => updateRetry({ attempts: enabled ? '2' : '1', allow: false })}
        >
          {t('Повторять при временных ошибках', 'Retry temporary failures')}
        </Toggle>
        {Number(retry.attempts) > 1 && (
          <>
            <p className={s.note}>
              {t(
                'Сетевые сбои, тайм-ауты и ответы 408, 429, 500, 502, 503, 504.',
                'Network errors, timeouts and HTTP 408, 429, 500, 502, 503, 504.',
              )}
            </p>
            <div className={s.pair}>
              <Select
                label={t('Попыток всего', 'Total attempts')}
                value={retry.attempts}
                onChange={(attempts) => updateRetry({ attempts })}
              >
                {[2, 3, 4, 5].map((n) => (
                  <option key={n}>{n}</option>
                ))}
              </Select>
              <Field
                label={t('Пауза, мс', 'Delay, ms')}
                value={retry.delay}
                placeholder="250"
                inputMode="numeric"
                onChange={(delay) => updateRetry({ delay })}
              />
            </div>
            {unsafeRetry(d.request.method) && (
              <Toggle checked={retry.allow} onChange={(allow) => updateRetry({ allow })}>
                {t(
                  'Разрешаю повторить операцию. Внешний сервис может выполнить её несколько раз.',
                  'Allow retries. The external service may perform this action more than once.',
                )}
              </Toggle>
            )}
          </>
        )}
      </section>
      <section className={s.section}>
        <Toggle checked={poll.enabled} onChange={(enabled) => updatePoll({ enabled })}>
          {t('Дождаться готовности результата', 'Wait for the result')}
        </Toggle>
        {poll.enabled && (
          <>
            <p className={s.note}>
              {t(
                'После успешного запроса проверяем статус сразу, затем через заданный интервал.',
                'Check the status immediately after success, then at the specified interval.',
              )}
            </p>
            <RequestFields
              request={poll.request}
              blockId={poll.id}
              poll
              change={(p) => updatePoll({ request: { ...poll.request, ...p } })}
            />
            <Expression
              mode="expression"
              context="poll"
              blockId={poll.id}
              label={t('Результат готов, если', 'Ready when')}
              value={poll.successWhen}
              onChange={(successWhen) => updatePoll({ successWhen })}
            />
            <Expression
              mode="expression"
              context="poll"
              blockId={poll.id}
              label={t('Ошибка, если', 'Failed when')}
              placeholder={t('Необязательно', 'Optional')}
              value={poll.failureWhen}
              onChange={(failureWhen) => updatePoll({ failureWhen })}
            />
            <p className={s.note}>
              {t('Условие ошибки проверяется первым.', 'Failure is checked first.')}
            </p>
            <div className={s.pair}>
              <Field
                label={t('Интервал, мс', 'Interval, ms')}
                inputMode="numeric"
                value={poll.interval}
                placeholder="2000"
                onChange={(interval) => updatePoll({ interval })}
              />
              <Field
                label={t('Срок ожидания, мс', 'Deadline, ms')}
                inputMode="numeric"
                value={poll.deadline}
                placeholder="120000"
                onChange={(deadline) => updatePoll({ deadline })}
              />
            </div>
          </>
        )}
      </section>
      <section className={s.section}>
        <h3>{t('Переходы', 'Routes')}</h3>
        <Destination
          label={t('Результат получен', 'Result received')}
          value={d.success}
          onChange={(success) => change({ ...d, success })}
        />
        <Destination
          failure
          label={t('Ошибка запроса', 'Request failed')}
          value={d.error}
          onChange={(error) => change({ ...d, error })}
        />
        <Destination
          failure
          label={t('Тайм-аут запроса', 'Request timeout')}
          value={d.timeout}
          onChange={(timeout) => change({ ...d, timeout })}
        />
        {poll.enabled && (
          <>
            <Destination
              failure
              label={t('Ошибка проверки', 'Status check failed')}
              value={poll.error}
              onChange={(error) => updatePoll({ error })}
            />
            <Destination
              failure
              label={t('Время ожидания истекло', 'Deadline reached')}
              value={poll.timeout}
              onChange={(timeout) => updatePoll({ timeout })}
            />
          </>
        )}
      </section>
    </>
  )
}
