alter table channels_gateway.outbox
    add column dialog_id uuid;

update channels_gateway.outbox
set dialog_id = (payload ->> 'dialogId')::uuid;

alter table channels_gateway.outbox
    alter column dialog_id set not null;

drop index if exists channels_gateway.idx_outbox_chat_pending;

alter table channels_gateway.outbox
    drop column channel_id,
    drop column external_chat_id;

create index if not exists idx_outbox_dialog_pending on channels_gateway.outbox (dialog_id, id) where processed_at is null and not failed;

comment on table channels_gateway.outbox is 'Ответы, которые шлюз отправляет на платформы по порядку внутри диалога.';
comment on column channels_gateway.outbox.id is 'Идентификатор строки, задаёт порядок отправки внутри диалога.';
comment on column channels_gateway.outbox.dialog_id is 'Диалог ответа в сервисе диалогов.';

create table if not exists channels_gateway.channel_poll_leases
(
    channel_id  uuid                                      not null,
    owner       uuid,
    lease_until timestamp(6) with time zone,
    cursor      varchar(255) default ''                   not null,
    constraint pk_channel_poll_leases primary key (channel_id),
    constraint fk_channel_poll_leases_on_channel_id foreign key (channel_id) references channels_gateway.channels on delete cascade
);

comment on table channels_gateway.channel_poll_leases is 'Аренды на получение обновлений канала запросами к платформе, одна строка на канал.';
comment on column channels_gateway.channel_poll_leases.channel_id is 'Канал, обновления которого получают по аренде.';
comment on column channels_gateway.channel_poll_leases.owner is 'Метка текущей аренды, создаётся заново при каждом захвате. Пусто, пока аренду никто не держит.';
comment on column channels_gateway.channel_poll_leases.lease_until is 'До этого времени аренду держит её владелец.';
comment on column channels_gateway.channel_poll_leases.cursor is 'Позиция, с которой платформа отдаст следующие обновления.';
