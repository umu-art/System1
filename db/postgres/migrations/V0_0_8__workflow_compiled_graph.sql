alter table workflow_validator.workflows
    add column compiled_graph jsonb;

create table workflow_validator.component_versions
(
    service_id uuid not null references owners.services on delete cascade,
    name text not null,
    version integer not null check (version > 0),
    definition jsonb not null,
    primary key (service_id, name, version)
);

update workflow_validator.blocks
set metadata = jsonb_set(metadata, '{syntaxVersion}', '1')
where type = 'send_message' and metadata->>'text' like '%{{%' and not metadata ? 'syntaxVersion';
