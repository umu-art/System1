-- name: UseLoginAttempt :one
-- Тратит одну попытку действующего кода и возвращает его хэш, параллельные попытки ждут друг друга на блокировке строки.
update owners.login_codes
set attempts = attempts + 1
where email = @email
  and expires > now()
  and attempts < @max_attempts::int
returning code_hash;

-- name: DeleteLoginCode :execrows
-- Удаляет код только с этим хэшем, чтобы не стереть новый код, отправленный за это время.
delete
from owners.login_codes
where email = @email
  and code_hash = @code_hash;

-- name: GetOwnerByEmail :one
select id, created, username, first_name, last_name, email, role
from owners.owners
where lower(email) = @email
  and not removed;

-- name: CreateOwnerByEmail :one
-- Если владельца с этим email уже создал параллельный запрос, ничего не вставляет и не возвращает строк.
insert into owners.owners (email)
values (@email)
on conflict (lower(email)) where not removed do nothing
returning id, created, username, first_name, last_name, email, role;

-- name: CreateOwnerWithNames :one
-- Если владельца с этим email уже создал параллельный запрос, ничего не вставляет и не возвращает строк.
insert into owners.owners (email, first_name, last_name)
values (@email, sqlc.narg(first_name), sqlc.narg(last_name))
on conflict (lower(email)) where not removed do nothing
returning id, created, username, first_name, last_name, email, role;

-- name: GetOwnerWithRole :one
select id, created, username, first_name, last_name, email, role
from owners.owners
where id = @id
  and not removed;

-- name: SaveLoginCode :execrows
-- Заменяет код на email новым, но не чаще раза в resend_interval: тогда ничего не меняет и возвращает 0 строк.
insert into owners.login_codes (email, created, expires, code_hash)
values (@email, now(), now() + @ttl::interval, @code_hash)
on conflict (email) do update
    set created   = excluded.created,
        expires   = excluded.expires,
        code_hash = excluded.code_hash,
        attempts  = 0
where owners.login_codes.created <= now() - @resend_interval::interval;
