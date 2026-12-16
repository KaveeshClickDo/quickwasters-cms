-- Staff accounts. Email addresses are unique ignoring case (users_email_key).

-- name: GetUserByID :one
-- A disabled account counts as gone, so its session ends.
select id, name, email, role
  from users
 where id = $1 and disabled_at is null;

-- name: GetUserByEmail :one
-- Disabled accounts too: sign-in refuses them, and create-admin enables them again.
select id, name, email, password_hash, role, disabled_at
  from users
 where lower(email) = lower(sqlc.arg('email')::text);

-- name: AdminListStaff :many
-- Every account, disabled ones too, by name (or email when there's no name).
select id, name, email, role, disabled_at
  from users
 order by lower(coalesce(nullif(name, ''), email)), lower(email);
