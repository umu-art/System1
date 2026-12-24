-- name: IsClientBlockedBot :one
select exists(select 1
              from dialogs.dialogs
              where id = @dialog_id
                and status = 'client_blocked_bot'
                and not removed);
