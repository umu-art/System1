alter table dialogs.messages
    add column buttons jsonb;

comment on column dialogs.messages.buttons is 'Кнопки под ответом, по порядку.';
