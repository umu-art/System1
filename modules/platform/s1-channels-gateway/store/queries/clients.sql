-- name: GetClientProfile :one
select display_name, language, phone, email
from dialogs.clients
where id = @id;
