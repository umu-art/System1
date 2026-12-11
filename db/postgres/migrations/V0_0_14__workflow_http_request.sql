create table if not exists workflow.http_requests
(
    run_id           uuid not null,
    sequence_number  integer not null,
    block_id         text not null,
    created_at       timestamp(6) with time zone default now() not null,
    ready_at         timestamp(6) with time zone default now() not null,
    started_at       timestamp(6) with time zone,
    completed_at     timestamp(6) with time zone,
    event_text       text,
    segment_steps    integer not null,
    deadline         timestamp(6) with time zone,
    outcome          text,
    http_status      integer,
    attempts         integer,
    error_message    text,
    constraint pk_http_requests primary key (run_id, sequence_number),
    constraint fk_http_requests_on_run_id foreign key (run_id) references workflow.runs on delete cascade
);

create index if not exists idx_http_requests_ready_at
    on workflow.http_requests (ready_at, run_id, sequence_number) where completed_at is null;
create index if not exists idx_http_requests_pending_by_run
    on workflow.http_requests (run_id, sequence_number) where completed_at is null;

comment on table workflow.http_requests is 'Очередь и история HTTP-шагов движка сценариев.';
comment on column workflow.http_requests.run_id is 'Запуск сценария.';
comment on column workflow.http_requests.sequence_number is 'Порядковый номер шага графа в рамках запуска.';
comment on column workflow.http_requests.block_id is 'Идентификатор блока сценария.';
comment on column workflow.http_requests.created_at is 'Время постановки запроса в очередь.';
comment on column workflow.http_requests.ready_at is 'Время готовности запроса или истечения аренды.';
comment on column workflow.http_requests.started_at is 'Время первого резервирования запроса воркером.';
comment on column workflow.http_requests.completed_at is 'Время сохранения исхода HTTP-шага.';
comment on column workflow.http_requests.event_text is 'Текст входящего события для вычисления выражений до завершения шага.';
comment on column workflow.http_requests.segment_steps is 'Число шагов текущего участка выполнения.';
comment on column workflow.http_requests.deadline is 'Дедлайн HTTP-вызовов текущего участка выполнения.';
comment on column workflow.http_requests.outcome is 'Исход выполнения HTTP-шага.';
comment on column workflow.http_requests.http_status is 'Код последнего HTTP-ответа.';
comment on column workflow.http_requests.attempts is 'Число попыток, отражённых в сохранённом результате.';
comment on column workflow.http_requests.error_message is 'Описание ошибки HTTP-шага.';
