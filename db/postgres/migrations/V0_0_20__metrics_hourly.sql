create schema if not exists metrics;

create table if not exists metrics.hourly
(
    service_id uuid not null references owners.services (id) on delete restrict,
    bucket timestamptz not null,
    platform text not null,
    client_id uuid,
    joins bigint not null,
    incoming bigint not null,
    sent bigint not null,
    failed bigint not null,
    pending bigint not null,
    attempts bigint not null,
    purchases bigint not null,
    refunds bigint not null,
    gross numeric(24,2) not null,
    returned numeric(24,2) not null,
    refreshed timestamptz not null default statement_timestamp(),
    constraint uk_hourly_slice unique nulls not distinct (service_id, bucket, platform, client_id)
);

comment on table metrics.hourly is 'Часовые итоги активности и продаж по сервису, платформе и клиенту.';
comment on column metrics.hourly.service_id is 'Сервис владельца.';
comment on column metrics.hourly.bucket is 'Начало часа по UTC.';
comment on column metrics.hourly.platform is 'Платформа по текущей привязке диалога или клиента.';
comment on column metrics.hourly.client_id is 'Клиент, если его удалось определить.';
comment on column metrics.hourly.joins is 'Новые подключения клиентов к сервису.';
comment on column metrics.hourly.incoming is 'Входящие сообщения.';
comment on column metrics.hourly.sent is 'Ответы, принятые платформой.';
comment on column metrics.hourly.failed is 'Ошибки отправки ответов.';
comment on column metrics.hourly.pending is 'Ответы в ожидании отправки.';
comment on column metrics.hourly.attempts is 'Созданные попытки платежа.';
comment on column metrics.hourly.purchases is 'Успешные платежи.';
comment on column metrics.hourly.refunds is 'Успешные полные возвраты по этим платежам.';
comment on column metrics.hourly.gross is 'Сумма успешных платежей в рублях.';
comment on column metrics.hourly.returned is 'Возвращённая сумма в рублях по часу создания платежа.';
comment on column metrics.hourly.refreshed is 'Время пересчёта строки.';
