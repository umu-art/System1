create schema sales;

create table sales.connections (
    id uuid primary key default gen_random_uuid(),
    service_id uuid not null references owners.services (id) on delete restrict,
    owner_id uuid not null references owners.owners (id) on delete restrict,
    shop_id text not null,
    test boolean not null,
    secret bytea not null,
    return_url text not null,
    active boolean not null default true,
    unique (service_id, owner_id, test, shop_id)
);

create unique index sales_active_shop on sales.connections(service_id, test) where active;

create table sales.payments (
    id uuid primary key default gen_random_uuid(),
    connection_id uuid not null references sales.connections (id) on delete restrict,
    attempt_id uuid not null,
    service_id uuid not null references owners.services (id) on delete restrict,
    run_id uuid not null,
    client_id uuid,
    order_id text not null,
    request jsonb not null,
    provider_request jsonb not null,
    provider_id text,
    payment_url text not null default '',
    status text not null default 'creating',
    event_id uuid not null default gen_random_uuid(),
    delivered boolean not null default false,
    attempts integer not null default 0,
    next_check timestamptz not null default now(),
    created timestamptz not null default now(),
    updated timestamptz not null default now(),
    unique (service_id, attempt_id),
    unique (connection_id, provider_id)
);

create index sales_history on sales.payments(service_id, client_id, created desc);

create index sales_pending on sales.payments(next_check) where not delivered;

create table sales.refunds (
    id uuid primary key default gen_random_uuid(),
    payment_id uuid not null unique references sales.payments (id) on delete restrict,
    request_key uuid not null,
    attempts integer not null default 0,
    next_check timestamptz not null default now(),
    provider_id text,
    status text not null default 'creating',
    created timestamptz not null default now()
);

comment on table sales.connections is 'Подключения магазинов ЮKassa.';
comment on column sales.connections.id is 'Идентификатор подключения.';
comment on column sales.connections.service_id is 'Сервис владельца.';
comment on column sales.connections.owner_id is 'Владелец, подтвердивший доступ к магазину.';
comment on column sales.connections.shop_id is 'Идентификатор магазина у провайдера.';
comment on column sales.connections.test is 'Признак тестового магазина.';
comment on column sales.connections.secret is 'Зашифрованный ключ API магазина.';
comment on column sales.connections.return_url is 'Адрес возврата покупателя.';
comment on column sales.connections.active is 'Подключение используется для новых платежей.';

comment on table sales.payments is 'Платежи сервиса и доставка их результатов движку.';
comment on column sales.payments.id is 'Идентификатор платежа.';
comment on column sales.payments.connection_id is 'Подключение магазина для этой попытки.';
comment on column sales.payments.attempt_id is 'Ключ идемпотентности запроса движка.';
comment on column sales.payments.service_id is 'Сервис сценария.';
comment on column sales.payments.run_id is 'Запуск, ожидающий оплату.';
comment on column sales.payments.client_id is 'Участник диалога при наличии.';
comment on column sales.payments.order_id is 'Заказ движка.';
comment on column sales.payments.request is 'Исходные данные для проверки повтора.';
comment on column sales.payments.provider_request is 'Сохранённое тело запроса к провайдеру.';
comment on column sales.payments.provider_id is 'Идентификатор платежа в ЮKassa.';
comment on column sales.payments.payment_url is 'Ссылка для покупателя.';
comment on column sales.payments.status is 'Последнее подтверждённое состояние попытки.';
comment on column sales.payments.event_id is 'Ключ повторной доставки события.';
comment on column sales.payments.delivered is 'Движок подтвердил обработку события.';
comment on column sales.payments.attempts is 'Число фоновых попыток с последнего успешного ответа.';
comment on column sales.payments.next_check is 'Время следующей сверки или доставки.';
comment on column sales.payments.created is 'Время создания записи.';
comment on column sales.payments.updated is 'Время последней сверки.';

comment on table sales.refunds is 'Полные возвраты платежей.';
comment on column sales.refunds.id is 'Идентификатор возврата и ключ идемпотентности у провайдера.';
comment on column sales.refunds.payment_id is 'Возвращаемый платёж.';
comment on column sales.refunds.request_key is 'Ключ идемпотентности запроса владельца.';
comment on column sales.refunds.attempts is 'Число фоновых попыток с последнего успешного ответа.';
comment on column sales.refunds.next_check is 'Время следующей сверки.';
comment on column sales.refunds.provider_id is 'Идентификатор возврата в ЮKassa.';
comment on column sales.refunds.status is 'Последнее известное состояние возврата.';
comment on column sales.refunds.created is 'Время создания записи.';
