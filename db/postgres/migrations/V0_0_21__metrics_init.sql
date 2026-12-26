create schema if not exists metrics;

create table if not exists metrics.hourly
(
    id            uuid                        default gen_random_uuid() not null,
    created       timestamp(6) with time zone default now()             not null,
    updated       timestamp(6) with time zone,
    service_id    uuid                                                  not null,
    bucket        timestamp(6) with time zone                           not null,
    platform      varchar(50)                                           not null,
    client_id     uuid,
    joins         integer                                               not null,
    incoming      integer                                               not null,
    sent          integer                                               not null,
    failed        integer                                               not null,
    pending       integer                                               not null,
    attempts      integer                                               not null,
    purchases     integer                                               not null,
    refunds       integer                                               not null,
    gross         numeric(24,2)                                         not null,
    returned      numeric(24,2)                                         not null,
    first_message timestamp(6) with time zone,
    first_attempt timestamp(6) with time zone,
    constraint pk_hourly primary key (id),
    constraint fk_hourly_on_service_id foreign key (service_id) references owners.services on delete cascade,
    constraint fk_hourly_on_client_id foreign key (client_id) references dialogs.clients on delete set null,
    constraint uk_hourly_service_id_bucket_platform_client_id unique (service_id, bucket, platform, client_id)
);

create table if not exists metrics.daily
(
    id              uuid                        default gen_random_uuid() not null,
    created         timestamp(6) with time zone default now()             not null,
    updated         timestamp(6) with time zone,
    service_id      uuid                                                  not null,
    day             date                                                  not null,
    platform        varchar(50)                                           not null,
    wau             integer                                               not null,
    mau             integer                                               not null,
    returning_count integer                                               not null,
    retention       numeric(5,2),
    constraint pk_daily primary key (id),
    constraint fk_daily_on_service_id foreign key (service_id) references owners.services on delete cascade,
    constraint uk_daily_service_id_day_platform unique (service_id, day, platform)
);

create index if not exists idx_hourly_client_id on metrics.hourly (client_id);
create index if not exists idx_daily_service_id_platform_day on metrics.daily (service_id, platform, day);

comment on table metrics.hourly is 'Часовые итоги активности и продаж по сервису, платформе и клиенту.';
comment on column metrics.hourly.id is 'Идентификатор записи.';
comment on column metrics.hourly.created is 'Время создания записи.';
comment on column metrics.hourly.updated is 'Время последнего обновления записи.';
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
comment on column metrics.hourly.first_message is 'Время первого входящего сообщения в интервале.';
comment on column metrics.hourly.first_attempt is 'Время создания первой попытки платежа в интервале.';

comment on table metrics.daily is 'Завершённые дневные расчёты аудитории и отметки готовности снимков.';
comment on column metrics.daily.id is 'Идентификатор записи.';
comment on column metrics.daily.created is 'Время создания записи.';
comment on column metrics.daily.updated is 'Время последнего обновления записи.';
comment on column metrics.daily.service_id is 'Сервис владельца.';
comment on column metrics.daily.day is 'Дата в московском часовом поясе.';
comment on column metrics.daily.platform is 'Канал или общее значение для всех каналов.';
comment on column metrics.daily.wau is 'Уникальные активные клиенты за семь дней.';
comment on column metrics.daily.mau is 'Уникальные активные клиенты за тридцать дней.';
comment on column metrics.daily.returning_count is 'Активные сегодня клиенты с активностью в предыдущие двадцать девять дней.';
comment on column metrics.daily.retention is 'Доля вчерашних новых клиентов, активных сегодня, в процентах.';
