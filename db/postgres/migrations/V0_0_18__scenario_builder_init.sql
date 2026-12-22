create schema if not exists scenario_builder;

create table if not exists scenario_builder.sessions
(
    id               uuid                        default gen_random_uuid()  not null,
    created          timestamp(6) with time zone default now()              not null,
    updated          timestamp(6) with time zone,
    service_id       uuid,
    owner_id         uuid,
    guest_token_hash varchar(64),
    constraint pk_sessions primary key (id),
    constraint fk_sessions_on_service_id foreign key (service_id) references owners.services on delete restrict,
    constraint fk_sessions_on_owner_id foreign key (owner_id) references owners.owners on delete restrict,
    constraint sessions_access_check check (num_nonnulls(service_id, owner_id, guest_token_hash) = 1)
);

create table if not exists scenario_builder.operations
(
    id           uuid                        default gen_random_uuid()  not null,
    created      timestamp(6) with time zone default now()              not null,
    session_id   uuid                                                   not null,
    kind         varchar(50)                                            not null,
    started_at   timestamp(6) with time zone,
    completed_at timestamp(6) with time zone,
    locked_until timestamp(6) with time zone,
    error_code   varchar(50),
    constraint pk_operations primary key (id),
    constraint fk_operations_on_session_id foreign key (session_id) references scenario_builder.sessions on delete cascade,
    constraint operations_started_at_check check (started_at is null or started_at >= created),
    constraint operations_completed_at_check check (
        completed_at is null or (
            completed_at >= coalesce(started_at, created)
            and (started_at is not null or error_code is not null)
        )
    ),
    constraint operations_locked_until_check check (
        (completed_at is null and locked_until is not null and locked_until > coalesce(started_at, created) and error_code is null)
        or (completed_at is not null and locked_until is null)
    )
);

create table if not exists scenario_builder.messages
(
    id           uuid                        default gen_random_uuid()  not null,
    created      timestamp(6) with time zone default now()              not null,
    operation_id uuid                                                   not null,
    role         varchar(50)                                            not null,
    text         text                                                   not null,
    constraint pk_messages primary key (id),
    constraint fk_messages_on_operation_id foreign key (operation_id) references scenario_builder.operations on delete cascade,
    constraint messages_text_check check (length(btrim(text)) > 0)
);

create table if not exists scenario_builder.events
(
    id           uuid                        default gen_random_uuid()  not null,
    created      timestamp(6) with time zone default now()              not null,
    operation_id uuid                                                   not null,
    kind         varchar(50)                                            not null,
    payload      jsonb                                                  not null,
    constraint pk_events primary key (id),
    constraint fk_events_on_operation_id foreign key (operation_id) references scenario_builder.operations on delete cascade
);

create table if not exists scenario_builder.snapshots
(
    id                  uuid                        default gen_random_uuid()  not null,
    created             timestamp(6) with time zone default now()              not null,
    operation_id        uuid                                                   not null,
    format_version      integer                                                not null,
    revision            integer                                                not null,
    specification       jsonb,
    validation          jsonb,
    workflow_builds     jsonb                       default '{}'::jsonb        not null,
    workflow_candidates jsonb                       default '{}'::jsonb        not null,
    constraint pk_snapshots primary key (id),
    constraint fk_snapshots_on_operation_id foreign key (operation_id) references scenario_builder.operations on delete cascade,
    constraint uk_snapshots_operation_id unique (operation_id),
    constraint snapshots_format_version_check check (format_version > 0),
    constraint snapshots_revision_check check (revision >= 0),
    constraint snapshots_workflows_check check (
        jsonb_typeof(workflow_builds) = 'object' and jsonb_typeof(workflow_candidates) = 'object'
    )
);

create index if not exists idx_sessions_service_id_created on scenario_builder.sessions (service_id, created desc, id desc) where service_id is not null;
create index if not exists idx_sessions_owner_id_created on scenario_builder.sessions (owner_id, created desc, id desc) where owner_id is not null;
create index if not exists idx_operations_session_id_created on scenario_builder.operations (session_id, created desc, id desc);
create unique index if not exists uk_operations_session_id_active on scenario_builder.operations (session_id) where completed_at is null;
create index if not exists idx_messages_operation_id_created on scenario_builder.messages (operation_id, created, id);
create index if not exists idx_events_operation_id_created on scenario_builder.events (operation_id, created, id);

comment on table scenario_builder.sessions is 'Сессии Copilot. Каждая сессия относится к сервису, личному чату владельца или гостю.';
comment on column scenario_builder.sessions.id is 'Идентификатор сессии.';
comment on column scenario_builder.sessions.created is 'Когда сессия создана.';
comment on column scenario_builder.sessions.updated is 'Когда сессия в последний раз изменялась.';
comment on column scenario_builder.sessions.service_id is 'Сервис, в котором открыт чат. Его владелец определяется по записи сервиса.';
comment on column scenario_builder.sessions.owner_id is 'Владелец личного чата без привязки к сервису.';
comment on column scenario_builder.sessions.guest_token_hash is 'Хеш токена доступа к гостевому чату. Сам токен не хранится.';

comment on table scenario_builder.operations is 'Запросы к Copilot. Одна запись объединяет входное сообщение, работу инструментов и результат обработки.';
comment on column scenario_builder.operations.id is 'Идентификатор запроса. При повторной доставке запроса остаётся тем же.';
comment on column scenario_builder.operations.created is 'Когда сервер принял запрос.';
comment on column scenario_builder.operations.session_id is 'Сессия, в которой получен запрос.';
comment on column scenario_builder.operations.kind is 'Вид действия владельца в чате.';
comment on column scenario_builder.operations.started_at is 'Когда началась обработка запроса.';
comment on column scenario_builder.operations.completed_at is 'Когда обработка завершилась. Пусто у незавершённого запроса.';
comment on column scenario_builder.operations.locked_until is 'До какого момента обработчик может записать результат. Пусто после завершения.';
comment on column scenario_builder.operations.error_code is 'Код причины сбоя. Заполнен при завершении с ошибкой.';

comment on table scenario_builder.messages is 'Переписка владельца с Copilot. Каждая запись соответствует одной видимой реплике чата.';
comment on column scenario_builder.messages.id is 'Идентификатор сообщения.';
comment on column scenario_builder.messages.created is 'Когда сообщение сохранено в системе.';
comment on column scenario_builder.messages.operation_id is 'Запрос, к которому относится сообщение.';
comment on column scenario_builder.messages.role is 'Роль автора сообщения.';
comment on column scenario_builder.messages.text is 'Текст сообщения, который видит владелец в чате.';

comment on table scenario_builder.events is 'Технические события обработки запроса к Copilot. По ним восстанавливается история работы инструментов.';
comment on column scenario_builder.events.id is 'Идентификатор события.';
comment on column scenario_builder.events.created is 'Когда событие записано.';
comment on column scenario_builder.events.operation_id is 'Запрос, при обработке которого возникло событие.';
comment on column scenario_builder.events.kind is 'Вид технического события.';
comment on column scenario_builder.events.payload is 'Данные события после удаления секретов.';

comment on table scenario_builder.snapshots is 'Снимки состояния проекта после успешных изменений. Один запрос создаёт не более одного снимка.';
comment on column scenario_builder.snapshots.id is 'Идентификатор снимка.';
comment on column scenario_builder.snapshots.created is 'Когда снимок сохранён.';
comment on column scenario_builder.snapshots.operation_id is 'Запрос, в результате которого изменился проект.';
comment on column scenario_builder.snapshots.format_version is 'Версия формата хранения снимка.';
comment on column scenario_builder.snapshots.revision is 'Номер редакции спецификации. Может совпадать у снимков с разными графами.';
comment on column scenario_builder.snapshots.specification is 'Требования к продукту и карта сценариев. Пусто до первого сохранения спецификации.';
comment on column scenario_builder.snapshots.validation is 'Результат проверки текущей спецификации. Пусто до её проверки.';
comment on column scenario_builder.snapshots.workflow_builds is 'Выбранные графы с результатами проверки и открытыми настройками по идентификаторам сценариев.';
comment on column scenario_builder.snapshots.workflow_candidates is 'Собранные варианты графов, ожидающие выбора Copilot.';
