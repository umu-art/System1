alter table owners.owners
    drop column password_hash,
    alter column username drop not null,
    alter column first_name drop not null,
    alter column last_name drop not null,
    add column role varchar(50) default 'classic' not null;

create table owners.login_codes
(
    email     varchar(255)                              not null,
    created   timestamp(6) with time zone default now() not null,
    expires   timestamp(6) with time zone               not null,
    code_hash varchar(64)                               not null,
    attempts  integer                     default 0     not null,
    constraint pk_login_codes primary key (email)
);

comment on column owners.owners.role is 'Роль владельца, определяет его права.';
comment on table owners.login_codes is 'Коды входа, отправленные на email. На один email действует один код.';
comment on column owners.login_codes.email is 'Email в нижнем регистре, на который отправлен код.';
comment on column owners.login_codes.created is 'Когда код отправлен.';
comment on column owners.login_codes.expires is 'До какого момента код действует.';
comment on column owners.login_codes.code_hash is 'Хэш кода. Сам код не хранится.';
comment on column owners.login_codes.attempts is 'Сколько раз код вводили неверно.';
