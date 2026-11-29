alter table dialogs.messages
    add column claim_id uuid,
    add column published_at timestamp(6) with time zone;

comment on column dialogs.messages.claim_id is 'Ключ обработчика, который взял входящее сообщение.';
comment on column dialogs.messages.published_at is 'Момент подтверждения публикации исходящего сообщения с заданным ID.';
