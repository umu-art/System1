alter table dialogs.messages
    add column claim_id uuid,
    add column published_at timestamp(6) with time zone;

comment on column dialogs.messages.claim_id is 'Ключ обработчика, который взял входящее сообщение.';
comment on column dialogs.messages.published_at is 'Момент подтверждения публикации исходящего сообщения с заданным ID.';

alter table workflow.runs
    add column dialog_id uuid,
    add column client_id uuid,
    add constraint runs_dialog_client_pair check ((dialog_id is null) = (client_id is null));

create index idx_runs_dialog_id_client_id_waiting on workflow.runs (dialog_id, client_id)
    where status = 'waiting_message' and dialog_id is not null;

create table workflow.inbound_messages
(
    id      uuid                        not null,
    created timestamp(6) with time zone default now() not null,
    run_id  uuid,
    constraint pk_inbound_messages primary key (id),
    constraint fk_inbound_messages_on_run_id foreign key (run_id) references workflow.runs on delete set null
);

create index idx_inbound_messages_run_id on workflow.inbound_messages (run_id) where run_id is not null;

create table workflow.outbound_messages
(
    run_id       uuid                        not null,
    sequence     integer                     not null,
    text         text                        not null,
    created      timestamp(6) with time zone default now() not null,
    next_attempt timestamp(6) with time zone default now() not null,
    constraint pk_outbound_messages primary key (run_id, sequence),
    constraint fk_outbound_messages_on_run_id foreign key (run_id) references workflow.runs on delete cascade
);

create index idx_outbound_messages_next_attempt on workflow.outbound_messages (next_attempt);

comment on table workflow.inbound_messages is 'Входящие сообщения s1-dialogs, обработанные транзакцией движка.';
comment on table workflow.outbound_messages is 'Исходящие тексты, которые движок передаёт в s1-dialogs.';
