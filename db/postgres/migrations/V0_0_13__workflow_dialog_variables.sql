create table if not exists workflow.dialog_variables (
    service_id uuid not null references owners.services (id) on delete restrict,
    dialog_id uuid not null references dialogs.dialogs (id) on delete restrict,
    variables jsonb not null,
    version bigint not null,
    primary key (service_id, dialog_id)
);

comment on table workflow.dialog_variables is 'Состояние сценариев, общее для запусков в одном диалоге сервиса.';
comment on column workflow.dialog_variables.service_id is 'Сервис, выполняющий сценарии.';
comment on column workflow.dialog_variables.dialog_id is 'Диалог, к которому относится состояние.';
comment on column workflow.dialog_variables.variables is 'Значения переменных диалога.';
comment on column workflow.dialog_variables.version is 'Версия состояния для проверки одновременных записей.';
