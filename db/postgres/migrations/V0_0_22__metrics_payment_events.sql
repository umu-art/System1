alter table metrics.hourly
    add column skipped integer not null default 0,
    add column successful_attempts integer not null default 0,
    add column completed_attempts integer not null default 0,
    add column orders integer not null default 0,
    add column paid_orders integer not null default 0,
    add column payment_seconds double precision[];

comment on column metrics.hourly.skipped is 'Ошибки без признаков попытки отправки.';
comment on column metrics.hourly.successful_attempts is 'Успешные попытки по часу создания.';
comment on column metrics.hourly.completed_attempts is 'Успешные и отменённые попытки по часу создания.';
comment on column metrics.hourly.orders is 'Запуски с входящим сообщением по часу старта.';
comment on column metrics.hourly.paid_orders is 'Запуски с успешной оплатой до завершения по часу старта.';
comment on column metrics.hourly.payment_seconds is 'Время до первого списания в секундах для каждого оплаченного заказа по часу списания.';
comment on column metrics.hourly.returned is 'Сумма полных и частичных возвратов по часу оплаты.';
comment on column metrics.hourly.platform is 'Платформа по привязке диалога или однозначной привязке клиента удалённого личного диалога.';

alter table metrics.daily add column calculation_version integer not null default 1;
comment on column metrics.daily.calculation_version is 'Версия формул. Снимки версии 1 требуют пересчёта по дате списания.';
