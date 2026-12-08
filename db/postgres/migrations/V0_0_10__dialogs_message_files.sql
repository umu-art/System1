alter table dialogs.messages
    add column file_ids uuid[] default '{}' not null,
    alter column text drop not null,
    add constraint messages_content_check check (text is not null or cardinality(file_ids) > 0);

comment on column dialogs.messages.text is 'Текст сообщения. Пусто, если в сообщении только файлы.';
comment on column dialogs.messages.file_ids is 'Файлы сообщения в файловом сервисе, по порядку.';
