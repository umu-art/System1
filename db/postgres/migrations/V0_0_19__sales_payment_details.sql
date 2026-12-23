alter table sales.payments
    alter column run_id drop not null,
    add column if not exists amount numeric(12,2) generated always as (
        case when request #>> '{amount,value}' ~ '^(0|[1-9][0-9]{0,9})[.][0-9]{2}$'
            then (request #>> '{amount,value}')::numeric(12,2) end
    ) stored,
    add column if not exists currency text generated always as (request #>> '{amount,currency}') stored,
    add column if not exists refund_check_at timestamptz,
    add column if not exists verified_at timestamptz,
    add column if not exists provider_created_at timestamptz,
    add column if not exists captured_at timestamptz,
    add column if not exists expires_at timestamptz,
    add column if not exists paid boolean,
    add column if not exists refundable boolean,
    add column if not exists payment_method_type text,
    add column if not exists income_amount numeric(12,2),
    add column if not exists income_currency text,
    add column if not exists provider_refunded_amount numeric(12,2),
    add column if not exists receipt_registration text,
    add column if not exists cancellation_party text,
    add column if not exists cancellation_reason text;

do $check_amounts$
declare invalid_payments bigint;
begin
    select count(*) into invalid_payments from sales.payments
    where amount is null or amount <= 0 or currency is distinct from 'RUB';
    if invalid_payments > 0 then
        raise warning 'Платежи с некорректной суммой или валютой исключены из обработки, требуется ручная сверка. Количество %', invalid_payments;
    end if;
end $check_amounts$;

comment on column sales.payments.run_id is 'Запуск сценария, отсутствует при отдельной пробной оплате владельца.';
comment on column sales.payments.amount is 'Сумма счёта из исходного запроса, сверяемая с суммой провайдера.';
comment on column sales.payments.currency is 'Валюта суммы счёта.';
comment on column sales.payments.refund_check_at is 'Поступило уведомление о внешнем возврате. До повторного чтения платежа у провайдера выдача приостановлена.';
comment on column sales.payments.verified_at is 'Время последнего сохранения проверенных реквизитов операции.';
comment on column sales.payments.provider_created_at is 'Время создания платежа у провайдера.';
comment on column sales.payments.captured_at is 'Время подтверждения списания у провайдера.';
comment on column sales.payments.expires_at is 'Предельное время проведения платежа у провайдера.';
comment on column sales.payments.paid is 'Признак оплаты в ответе провайдера.';
comment on column sales.payments.refundable is 'Возможность возврата на момент сверки платежа.';
comment on column sales.payments.payment_method_type is 'Тип способа оплаты без реквизитов.';
comment on column sales.payments.income_amount is 'Сумма к зачислению магазину по данным провайдера.';
comment on column sales.payments.income_currency is 'Валюта зачисления магазину.';
comment on column sales.payments.provider_refunded_amount is 'Возвращённая сумма в валюте платежа на момент сверки.';
comment on column sales.payments.receipt_registration is 'Состояние регистрации чека платежа.';
comment on column sales.payments.cancellation_party is 'Инициатор отмены платежа.';
comment on column sales.payments.cancellation_reason is 'Код причины отмены платежа.';

alter table sales.refunds
    add column if not exists verified_at timestamptz,
    add column if not exists provider_created_at timestamptz,
    add column if not exists receipt_registration text,
    add column if not exists cancellation_party text,
    add column if not exists cancellation_reason text;

comment on column sales.refunds.verified_at is 'Время последнего сохранения проверенных данных возврата.';
comment on column sales.refunds.provider_created_at is 'Время создания возврата у провайдера.';
comment on column sales.refunds.receipt_registration is 'Состояние регистрации чека возврата.';
comment on column sales.refunds.cancellation_party is 'Инициатор отмены возврата.';
comment on column sales.refunds.cancellation_reason is 'Код причины отмены возврата.';

create or replace view sales.payment_analytics as
select p.id as payment_id, p.provider_id, p.service_id, p.run_id, p.client_id, p.order_id, c.shop_id, c.test,
       p.created, p.verified_at, p.provider_created_at, p.captured_at, p.expires_at,
       p.status, p.amount, p.currency, p.paid, p.payment_method_type, p.income_amount, p.income_currency,
       p.receipt_registration, p.cancellation_party, p.cancellation_reason, p.refundable,
       p.delivered as event_delivered, p.attempts, p.next_check,
       f.id as refund_id, f.provider_id as provider_refund_id,
       case when p.provider_refunded_amount=p.amount and p.amount>0 then 'succeeded'
            when p.refund_check_at is not null then 'pending'
            else f.status end as refund_status,
       f.created as refund_created, f.provider_created_at as provider_refund_created_at, f.verified_at as refund_verified_at,
       f.receipt_registration as refund_receipt_registration, f.cancellation_party as refund_cancellation_party,
       f.cancellation_reason as refund_cancellation_reason,
       case when f.status = 'succeeded' then p.amount else p.provider_refunded_amount end as refunded_amount
from sales.payments p
join sales.connections c on c.id = p.connection_id
left join sales.refunds f on f.payment_id = p.id;

comment on view sales.payment_analytics is 'Платежи с подтверждёнными данными провайдера и полными возвратами без содержимого запросов и платёжных ссылок.';
comment on column sales.payment_analytics.refunded_amount is 'Известная сумма возврата в валюте платежа с учётом полного возврата через сервис.';
