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
