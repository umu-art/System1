create schema if not exists files;

create table if not exists files.files
(
    id         uuid                        default gen_random_uuid()  not null,
    created    timestamp(6) with time zone default now()              not null,
    updated    timestamp(6) with time zone,
    name       varchar(255),
    service_id uuid                                                   not null,
    dialog_id  uuid,
    kind       varchar(50)                                            not null,
    mime_type  varchar(255)                                           not null,
    size       bigint                                                 not null,
    removed    boolean                     default false              not null,
    constraint pk_files primary key (id),
    constraint fk_files_on_service_id foreign key (service_id) references owners.services on delete restrict,
    constraint fk_files_on_dialog_id foreign key (dialog_id) references dialogs.dialogs on delete restrict
);

create index if not exists idx_files_dialog_id_created on files.files (dialog_id, created desc) where not removed;
create index if not exists idx_files_service_id_created on files.files (service_id, created desc) where dialog_id is null and not removed;

comment on table files.files is 'Файлы диалогов и общие файлы сервисов. Содержимое лежит в S3, здесь только данные о файле.';
comment on column files.files.id is 'Идентификатор файла.';
comment on column files.files.created is 'Когда файл сохранён.';
comment on column files.files.updated is 'Когда запись последний раз изменялась.';
comment on column files.files.name is 'Имя файла.';
comment on column files.files.service_id is 'Сервис, которому принадлежит файл.';
comment on column files.files.dialog_id is 'Диалог, к которому относится файл. Пусто у общих файлов сервиса.';
comment on column files.files.kind is 'Вид файла.';
comment on column files.files.mime_type is 'MIME-тип файла.';
comment on column files.files.size is 'Размер файла в байтах.';
comment on column files.files.removed is 'Файл удалён (мягкое удаление). Содержимое в S3 остаётся.';

alter table dialogs.messages
    add column file_ids uuid[] default '{}' not null,
    alter column text drop not null,
    add constraint messages_content_check check (text is not null or cardinality(file_ids) > 0);

comment on column dialogs.messages.text is 'Текст сообщения. Пусто, если в сообщении только файлы.';
comment on column dialogs.messages.file_ids is 'Файлы сообщения в файловом сервисе, по порядку.';
