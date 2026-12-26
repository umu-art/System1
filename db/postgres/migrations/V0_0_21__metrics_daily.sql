alter table metrics.hourly
    add column if not exists first_message timestamptz,
    add column if not exists first_attempt timestamptz;

comment on column metrics.hourly.first_message is 'Время первого входящего сообщения в интервале.';
comment on column metrics.hourly.first_attempt is 'Время создания первой попытки платежа в интервале.';

create table if not exists metrics.daily
(
    service_id uuid not null references owners.services (id) on delete restrict,
    day date not null,
    platform text not null,
    wau bigint not null,
    mau bigint not null,
    returning_count bigint not null,
    retention numeric(5,2),
    refreshed timestamptz not null default statement_timestamp(),
    primary key (service_id, day, platform)
);

comment on table metrics.daily is 'Завершённые дневные расчёты аудитории и отметки готовности снимков.';
comment on column metrics.daily.service_id is 'Сервис владельца.';
comment on column metrics.daily.day is 'Дата в московском часовом поясе.';
comment on column metrics.daily.platform is 'Канал или общее значение для всех каналов.';
comment on column metrics.daily.wau is 'Уникальные активные клиенты за семь дней.';
comment on column metrics.daily.mau is 'Уникальные активные клиенты за тридцать дней.';
comment on column metrics.daily.returning_count is 'Активные сегодня клиенты с активностью в предыдущие двадцать девять дней.';
comment on column metrics.daily.retention is 'Доля вчерашних новых клиентов, активных сегодня, в процентах.';
comment on column metrics.daily.refreshed is 'Время формирования снимка.';
