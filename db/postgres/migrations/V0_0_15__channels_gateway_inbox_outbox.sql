alter table channels_gateway.channels
    add column secret varchar(255) default md5(random()::text) not null;

alter table channels_gateway.channels
    alter column secret drop default;

comment on column channels_gateway.channels.secret is 'Секрет канала, по которому шлюз проверяет, что обновление прислала платформа.';

create table if not exists channels_gateway.inbox
(
    id               bigint generated always as identity                   not null,
    created          timestamp(6) with time zone default now()              not null,
    channel_id       uuid                                                   not null,
    external_chat_id varchar(255)                                           not null,
    dedup_key        varchar(255)                                           not null,
    payload          jsonb                                                  not null,
    attempts         integer                     default 0                  not null,
    next_try_at      timestamp(6) with time zone default now()              not null,
    locked_until     timestamp(6) with time zone,
    locked_by        uuid,
    processed_at     timestamp(6) with time zone,
    failed           boolean                     default false              not null,
    constraint pk_inbox primary key (id),
    constraint fk_inbox_on_channel_id foreign key (channel_id) references channels_gateway.channels on delete cascade,
    constraint uk_inbox_channel_id_dedup_key unique (channel_id, dedup_key)
);

create table if not exists channels_gateway.outbox
(
    id               bigint generated always as identity                   not null,
    created          timestamp(6) with time zone default now()              not null,
    message_id       uuid                                                   not null,
    channel_id       uuid                                                   not null,
    external_chat_id varchar(255)                                           not null,
    payload          jsonb                                                  not null,
    sent_external_id varchar(255),
    send_failed      boolean                     default false              not null,
    attempts         integer                     default 0                  not null,
    next_try_at      timestamp(6) with time zone default now()              not null,
    locked_until     timestamp(6) with time zone,
    locked_by        uuid,
    processed_at     timestamp(6) with time zone,
    failed           boolean                     default false              not null,
    constraint pk_outbox primary key (id),
    constraint fk_outbox_on_channel_id foreign key (channel_id) references channels_gateway.channels on delete cascade,
    constraint uk_outbox_message_id unique (message_id)
);

create index if not exists idx_inbox_chat_pending on channels_gateway.inbox (channel_id, external_chat_id, id) where processed_at is null and not failed;
create index if not exists idx_outbox_chat_pending on channels_gateway.outbox (channel_id, external_chat_id, id) where processed_at is null and not failed;

comment on table channels_gateway.inbox is 'Обновления от платформ, которые шлюз сохранил и обрабатывает по порядку внутри чата.';
comment on column channels_gateway.inbox.id is 'Идентификатор строки, задаёт порядок обработки внутри чата.';
comment on column channels_gateway.inbox.created is 'Когда обновление сохранено.';
comment on column channels_gateway.inbox.channel_id is 'Канал, бот которого получил обновление.';
comment on column channels_gateway.inbox.external_chat_id is 'Идентификатор чата на платформе.';
comment on column channels_gateway.inbox.dedup_key is 'Ключ, по которому повторно присланное обновление не сохраняется второй раз.';
comment on column channels_gateway.inbox.payload is 'Обновление в том виде, в каком его прислала платформа.';
comment on column channels_gateway.inbox.attempts is 'Сколько попыток обработки завершилось временной ошибкой.';
comment on column channels_gateway.inbox.next_try_at is 'Раньше этого времени строку не берут в обработку.';
comment on column channels_gateway.inbox.locked_until is 'До этого времени строку обрабатывает взявший её обработчик.';
comment on column channels_gateway.inbox.locked_by is 'Обработчик, который взял строку. Пусто, пока строку никто не обрабатывает.';
comment on column channels_gateway.inbox.processed_at is 'Когда обработка закончилась. Пусто, пока строка не обработана.';
comment on column channels_gateway.inbox.failed is 'Обработка закончилась ошибкой, строка больше не обрабатывается.';

comment on table channels_gateway.outbox is 'Ответы, которые шлюз отправляет на платформы по порядку внутри чата.';
comment on column channels_gateway.outbox.id is 'Идентификатор строки, задаёт порядок отправки внутри чата.';
comment on column channels_gateway.outbox.created is 'Когда ответ сохранён.';
comment on column channels_gateway.outbox.message_id is 'Сообщение ответа в сервисе диалогов.';
comment on column channels_gateway.outbox.channel_id is 'Канал, через бота которого уходит ответ.';
comment on column channels_gateway.outbox.external_chat_id is 'Идентификатор чата на платформе.';
comment on column channels_gateway.outbox.payload is 'Ответ в том виде, в каком он пришёл из очереди.';
comment on column channels_gateway.outbox.sent_external_id is 'Идентификатор первого отправленного сообщения на платформе. Пусто, пока ответ не отправлен.';
comment on column channels_gateway.outbox.send_failed is 'Отправка ответа прекращена, ответ больше не отправляется.';
comment on column channels_gateway.outbox.attempts is 'Сколько попыток обработки завершилось временной ошибкой.';
comment on column channels_gateway.outbox.next_try_at is 'Раньше этого времени строку не берут в обработку.';
comment on column channels_gateway.outbox.locked_until is 'До этого времени строку обрабатывает взявший её обработчик.';
comment on column channels_gateway.outbox.locked_by is 'Обработчик, который взял строку. Пусто, пока строку никто не обрабатывает.';
comment on column channels_gateway.outbox.processed_at is 'Когда обработка закончилась. Пусто, пока строка не обработана.';
comment on column channels_gateway.outbox.failed is 'Обработка закончилась ошибкой, строка больше не обрабатывается.';
