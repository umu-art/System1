-- name: CreateOwner :one
insert into owners.owners (username, first_name, last_name, email, password_hash)
values (@username, @first_name, @last_name, @email, @password_hash)
returning id, created, username, first_name, last_name, email;
