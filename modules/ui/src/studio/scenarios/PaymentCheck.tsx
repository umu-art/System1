import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Dialog } from 'radix-ui'
import { useState } from 'react'
import { ResponseError, type WorkflowRunDto } from 's1-ui-api'
import { salesConnection, useTestInvoice } from '@/lib/use-sales'
import { salesApi, workflowsApi } from '../api'
import { useLocale } from '../locale'
import { Icon } from '../Icon'
import { studioPath } from '../routes'
import { historyKey } from '../dialogs/history'
import confirm from '../Confirmation.module.css'
import { paymentEntries } from './workflow'
import { useWorkflowGraphs } from './useWorkflowGraphs'
import css from './PaymentCheck.module.css'

type Entry = ReturnType<typeof paymentEntries>[number]
type Recipient = { dialogId: string; clientId: string; name: string }
type Props = { serviceId: string; userId: string } & (
  | { entries: Entry[]; recipient?: never }
  | { recipient: Recipient; entries?: never }
)

const entryKey = (entry: Entry) => entry.workflowId + '/' + entry.entryBlockId
const finished = (run?: WorkflowRunDto) => run?.status === 'completed' || run?.status === 'failed'

export function PaymentCheck({ serviceId, userId, entries, recipient }: Props) {
  const { t } = useLocale()
  const cache = useQueryClient()
  const [open, setOpen] = useState(false)
  const [selected, setSelected] = useState('')
  const [started, setStarted] = useState<WorkflowRunDto>()
  const [requestId, setRequestId] = useState(() => crypto.randomUUID())
  const [text, setText] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const shop = useQuery({
    ...salesConnection(salesApi, serviceId, true),
    enabled: open && !started,
  })
  const { list, items, graphs } = useWorkflowGraphs(
    serviceId,
    userId,
    open && !!recipient && !started && !!shop.data?.test,
  )
  const choices =
    entries ??
    items.flatMap(({ workflowId }, i) =>
      graphs[i].isError ? [] : paymentEntries(workflowId, graphs[i].data),
    )
  const loading = !!recipient && (list.isPending || graphs.some((query) => query.isPending))
  const choice =
    choices.find((entry) => entryKey(entry) === selected) ??
    (!recipient && !selected && choices.length === 1 ? choices[0] : undefined)
  const runKey = ['studio', userId, serviceId, 'test-payment-run', started?.runId]
  const current = useQuery({
    queryKey: runKey,
    enabled: open && !!started,
    initialData: started,
    queryFn: async ({ signal }) => {
      const result = await workflowsApi.getWorkflowRun(
        { userId, runId: started!.runId },
        { signal },
      )
      if (
        !result.testPayments ||
        result.runId !== started!.runId ||
        result.workflowId !== started!.workflowId
      )
        throw new Error('Unexpected test run')
      return result
    },
    refetchInterval: ({ state: { data } }) =>
      finished(data) || (!recipient && data?.status === 'waiting_message') ? false : 4000,
    retry: false,
  })
  const run = current.data
  const { paymentId, payment, invoice } = useTestInvoice(salesApi, serviceId, run, open)
  const standaloneReply = !recipient && run?.status === 'waiting_message'

  async function submit() {
    if (busy) return
    setBusy(true)
    setError('')
    try {
      if (!run && choice && shop.data?.test && !shop.isError) {
        const { entryBlockId, workflowId } = choice
        const result = await workflowsApi.startWorkflowTestRun({
          userId,
          startWorkflowRunRequest: {
            runId: requestId,
            workflowId,
            entryBlockId,
            dialogId: recipient?.dialogId,
            clientId: recipient?.clientId,
          },
        })
        if (!result.testPayments || result.runId !== requestId || result.workflowId !== workflowId)
          throw new Error('Unexpected test run')
        setStarted(result)
        if (recipient)
          void cache.invalidateQueries({ queryKey: historyKey(serviceId, recipient.dialogId) })
      } else if (run && standaloneReply && text.trim()) {
        const result = await workflowsApi.acceptWorkflowRunEvent({
          userId,
          runId: run.runId,
          workflowTextEvent: { eventId: requestId, text: text.trim() },
        })
        if (
          !result.testPayments ||
          result.runId !== run.runId ||
          result.workflowId !== run.workflowId
        )
          throw new Error('Unexpected test run')
        await cache.cancelQueries({ queryKey: runKey })
        cache.setQueryData(runKey, result)
        setText('')
      } else return
      setRequestId(crypto.randomUUID())
    } catch (cause) {
      if (cause instanceof ResponseError && cause.response.status === 409) {
        if (run) void current.refetch()
        else void shop.refetch()
        setError(
          t(
            'Состояние изменилось. Проверьте запуск и подключение кассы.',
            'The state changed. Check the run and test store connection.',
          ),
        )
      } else {
        setError(
          t(
            'Не удалось продолжить проверку. Повторите попытку.',
            'Could not continue the test. Try again.',
          ),
        )
      }
    } finally {
      setBusy(false)
    }
  }

  return (
    <Dialog.Root
      open={open}
      onOpenChange={(next) => {
        if (busy) return
        setOpen(next)
        if (!next && finished(run)) {
          setStarted(undefined)
          setSelected('')
          setText('')
        }
        setError('')
      }}
    >
      <Dialog.Trigger className={css.trigger} data-conversation={!!recipient}>
        <Icon name="card" size={16} />
        {run && !finished(run)
          ? t('Ход проверки', 'View test')
          : t('Проверить оплату', 'Test payment')}
      </Dialog.Trigger>
      <Dialog.Portal>
        <Dialog.Overlay className={confirm.overlay} />
        <Dialog.Content className={confirm.dialog} onKeyDown={(event) => event.stopPropagation()}>
          <Dialog.Title>{t('Тестовая оплата в сценарии', 'Test workflow payment')}</Dialog.Title>
          <Dialog.Description>
            {t(
              'Деньги не спишутся. Сообщения, запросы к другим сервисам и выдача заказа будут реальными.',
              'No money will be charged. Messages, external requests and order fulfillment are real.',
            )}
          </Dialog.Description>
          {recipient && (
            <p className={css.recipient}>
              {t('Сообщения получит ', 'Messages will be sent to ')}
              <bdi>{recipient.name}</bdi>
            </p>
          )}
          {!run &&
            (shop.isPending ? (
              <p>{t('Проверяем кассу…', 'Checking the store…')}</p>
            ) : shop.isError ? (
              <p role="alert">{t('Не удалось проверить кассу.', 'Could not check the store.')}</p>
            ) : !shop.data?.test ? (
              <p>
                <a
                  className={css.link}
                  href={studioPath(serviceId, { section: 'settings', tab: 'payments' })}
                >
                  {t('Подключить тестовую кассу в настройках', 'Connect a test store in settings')}
                </a>
              </p>
            ) : (
              <>
                <p>
                  {t('Тестовый магазин №', 'Test store #')}
                  {shop.data.shopId}
                </p>
                {loading ? (
                  <p>{t('Загружаем сценарии…', 'Loading workflows…')}</p>
                ) : !choices.length ? (
                  <p>
                    {t('Нет доступных сценариев с оплатой.', 'No payment workflows available.')}
                  </p>
                ) : (
                  <label className={css.field}>
                    {t('Точка входа', 'Entry point')}
                    <select
                      value={choice ? entryKey(choice) : ''}
                      disabled={busy}
                      onChange={(event) => {
                        setSelected(event.target.value)
                        setRequestId(crypto.randomUUID())
                        setError('')
                      }}
                    >
                      <option disabled value="">
                        {t('Выберите сценарий', 'Choose a workflow')}
                      </option>
                      {choices.map((entry) => (
                        <option key={entryKey(entry)} value={entryKey(entry)}>
                          {entry.title} · {entry.entryBlockId}
                          {recipient && ' · ' + entry.workflowId.slice(0, 8)}
                        </option>
                      ))}
                    </select>
                  </label>
                )}
                {recipient && (list.isError || graphs.some((item) => item.isError)) && (
                  <p role="alert">
                    {t(
                      'Часть сценариев не загрузилась. Откройте проверку заново.',
                      'Some workflows failed to load. Reopen this test.',
                    )}
                  </p>
                )}
              </>
            ))}
          {run && (
            <section aria-live="polite">
              <p>
                {t('Запуск ', 'Run ')}
                <bdi>{run.runId}</bdi>
              </p>
              {run.status === 'waiting_http' && (
                <p>{t('Ждём ответ сервиса…', 'Waiting for the service…')}</p>
              )}
              {run.status === 'waiting_payment' &&
                (invoice ? (
                  <p>
                    <a
                      className={css.link}
                      href={invoice.paymentUrl}
                      target="_blank"
                      rel="noopener noreferrer"
                    >
                      {t('Открыть тестовую оплату', 'Open test checkout')} · {invoice.amount.value}{' '}
                      {invoice.amount.currency}
                    </a>
                  </p>
                ) : (
                  <p>{t('Ждём подтверждения платежа.', 'Waiting for payment confirmation.')}</p>
                ))}
              {run.status === 'waiting_message' &&
                (recipient ? (
                  <p>{t('Ждём ответа в диалоге.', 'Waiting for a reply in the conversation.')}</p>
                ) : (
                  <label className={css.field}>
                    {t('Ответ для сценария', 'Reply to the workflow')}
                    <input
                      value={text}
                      disabled={busy}
                      onChange={(event) => {
                        setText(event.target.value)
                        setRequestId(crypto.randomUUID())
                      }}
                    />
                  </label>
                ))}
              {run.status === 'completed' && (
                <p>{t('Сценарий завершён.', 'Workflow completed.')}</p>
              )}
              {run.status === 'failed' && (
                <p role="alert">{run.error || t('Ошибка сценария.', 'Workflow failed.')}</p>
              )}
              {(current.isError || payment.isError) && (
                <p role="alert">
                  {t('Не удалось обновить статус.', 'Could not refresh the status.')}
                </p>
              )}
            </section>
          )}
          {error && <p role="alert">{error}</p>}
          <div>
            <Dialog.Close disabled={busy}>{t('Закрыть', 'Close')}</Dialog.Close>
            {!run && shop.isError && (
              <button onClick={() => void shop.refetch()}>{t('Повторить', 'Retry')}</button>
            )}
            {!run && shop.data?.test && !shop.isError && (
              <button disabled={busy || loading || !choice} onClick={submit}>
                {t('Запустить с тестовой кассой', 'Start with test store')}
              </button>
            )}
            {standaloneReply && (
              <button disabled={busy || !text.trim()} onClick={submit}>
                {t('Отправить', 'Send')}
              </button>
            )}
            {run && !finished(run) && !standaloneReply && (
              <button
                disabled={current.isFetching || payment.isFetching}
                onClick={() => {
                  void current.refetch()
                  if (paymentId) void payment.refetch()
                }}
              >
                {t('Обновить статус', 'Refresh status')}
              </button>
            )}
          </div>
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  )
}
