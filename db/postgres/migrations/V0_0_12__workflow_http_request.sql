alter table workflow.runs
    add column next_http_request_at timestamp(6) with time zone,
    add column http_request jsonb,
    add constraint runs_http_request_schedule check (
        (http_request is null and next_http_request_at is null)
        or (http_request is not null and next_http_request_at is not null and next_http_poll_at is null)
    );

create index if not exists idx_runs_next_http_request_at on workflow.runs (next_http_request_at, id)
    where status = 'waiting_http';

comment on column workflow.runs.next_http_request_at is 'Время запуска HTTP-блока или истечения его аренды.';
comment on column workflow.runs.http_request is 'Сохранённое продолжение графа для HTTP-блока.';
