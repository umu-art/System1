-- name: CanUserSeeService :one
select exists (select 1
               from owners.services
               where id = @service_id
                 and not removed
                 and (@can_see_all_services::boolean or owner_id = @user_id));
