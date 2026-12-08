alter table workflow.runs
    add column next_http_poll_at timestamp(6) with time zone;

create index idx_runs_next_http_poll_at on workflow.runs (next_http_poll_at, id)
    where status = 'waiting_http';

comment on column workflow.runs.next_http_poll_at is 'Время следующей проверки внешнего HTTP-задания.';
