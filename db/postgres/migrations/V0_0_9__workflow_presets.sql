create table workflow_validator.preset_versions
(
    preset_type text not null,
    version integer not null check (version > 0),
    definition jsonb not null,
    primary key (preset_type, version),
    check (definition->>'name' = preset_type and (definition->>'version')::integer = version)
);
