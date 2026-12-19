create table if not exists channels_gateway.channel_poll_leases
(
    channel_id  uuid                                      not null,
    owner       uuid,
    lease_until timestamp(6) with time zone,
    cursor      varchar(255) default ''                   not null,
    constraint pk_channel_poll_leases primary key (channel_id),
    constraint fk_channel_poll_leases_on_channel_id foreign key (channel_id) references channels_gateway.channels on delete cascade
);

comment on table channels_gateway.channel_poll_leases is 'Аренды на получение обновлений канала запросами к платформе, одна строка на канал.';
comment on column channels_gateway.channel_poll_leases.channel_id is 'Канал, обновления которого получают по аренде.';
comment on column channels_gateway.channel_poll_leases.owner is 'Метка текущей аренды, создаётся заново при каждом захвате. Пусто, пока аренду никто не держит.';
comment on column channels_gateway.channel_poll_leases.lease_until is 'До этого времени аренду держит её владелец.';
comment on column channels_gateway.channel_poll_leases.cursor is 'Позиция, с которой платформа отдаст следующие обновления.';
