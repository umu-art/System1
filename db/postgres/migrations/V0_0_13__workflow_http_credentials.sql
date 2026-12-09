create table if not exists workflow.http_credentials (
    service_id uuid not null references owners.services (id) on delete restrict,
    owner_id uuid not null references owners.owners (id) on delete restrict,
    origin text not null,
    name text not null,
    secret bytea not null,
    primary key (service_id, owner_id, origin, name)
);

comment on table workflow.http_credentials is 'Ключи внешних HTTP API для сценариев сервиса.';
comment on column workflow.http_credentials.service_id is 'Сервис, для которого сохранён ключ.';
comment on column workflow.http_credentials.owner_id is 'Владелец сервиса, сохранивший ключ.';
comment on column workflow.http_credentials.origin is 'Адрес источника HTTPS, которому можно передавать ключ.';
comment on column workflow.http_credentials.name is 'Имя ключа, на которое ссылается граф.';
comment on column workflow.http_credentials.secret is 'Зашифрованное значение ключа.';
