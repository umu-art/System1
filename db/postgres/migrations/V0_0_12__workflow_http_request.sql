create table if not exists workflow.http_requests
(
    run_id         uuid not null,
    ready_at       timestamp(6) with time zone default now() not null,
    event_text     text not null,
    segment_steps  integer not null,
    deadline       timestamp(6) with time zone,
    started        boolean default false not null,
    constraint pk_http_requests primary key (run_id),
    constraint fk_http_requests_on_run_id foreign key (run_id) references workflow.runs on delete cascade
);

create index if not exists idx_http_requests_ready_at on workflow.http_requests (ready_at, run_id);

comment on table workflow.http_requests is 'Очередь HTTP-шагов движка сценариев.';
comment on column workflow.http_requests.run_id is 'Запуск, приостановленный на HTTP-шаге.';
comment on column workflow.http_requests.ready_at is 'Время запуска HTTP-шага или истечения его аренды.';
comment on column workflow.http_requests.event_text is 'Текст входящего события для вычисления выражений.';
comment on column workflow.http_requests.segment_steps is 'Число шагов текущего участка выполнения.';
comment on column workflow.http_requests.deadline is 'Дедлайн HTTP-вызовов текущего участка выполнения.';
comment on column workflow.http_requests.started is 'Признак резервирования запроса воркером.';
