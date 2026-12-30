create table if not exists workflow.http_limits
(
    service_id    uuid not null,
    window_start  timestamp(6) with time zone not null,
    attempts      integer not null,
    constraint pk_http_limits primary key (service_id),
    constraint fk_http_limits_on_service_id foreign key (service_id) references owners.services on delete restrict
);

comment on table workflow.http_limits is 'Общий для реплик движка счётчик исходящих HTTP-запросов сервиса.';
comment on column workflow.http_limits.service_id is 'Сервис, которому принадлежит сценарий.';
comment on column workflow.http_limits.window_start is 'Начало минуты, за которую зарезервированы попытки.';
comment on column workflow.http_limits.attempts is 'Число зарезервированных попыток в этой минуте.';
