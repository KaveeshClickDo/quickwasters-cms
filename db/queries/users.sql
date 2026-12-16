-- Staff accounts. Email addresses are unique ignoring case (users_email_key).

-- name: GetUserByID :one
-- A disabled account counts as gone, so its session ends.
select id, name, email, role
  from users
 where id = $1 and disabled_at is null;

-- name: GetUserByEmail :one
-- Disabled accounts too: sign-in refuses them, and create-admin enables them again.
select id, name, email, password_hash, role, disabled_at, locked_until
  from users
 where lower(email) = lower(sqlc.arg('email')::text);

-- name: AdminListStaff :many
-- Every account, disabled ones too, by name (or email when there's no name).
select u.id, u.name, u.email, u.role, u.disabled_at, u.last_login_at, (u.password_hash <> '')::bool as has_password,
       u.locked_until, u.totp_enabled_at
  from users u
 order by lower(coalesce(nullif(u.name, ''), u.email)), lower(u.email);

-- name: AdminGetStaff :one
select u.id, u.name, u.email, u.role, u.disabled_at, u.last_login_at, (u.password_hash <> '')::bool as has_password,
       u.locked_until, u.totp_enabled_at
  from users u
 where u.id = $1;

-- name: AdminCreateStaff :one
-- An invited account: it has no password until the person sets one from the invite.
insert into users (email, name, role)
values (sqlc.arg('email'), sqlc.arg('name'), sqlc.arg('role'))
returning id;

-- name: AdminLockOwners :many
-- The enabled owners, locked until the transaction ends, so two changes at once can't leave none.
select id from users where role = 'owner' and disabled_at is null order by id for update;

-- name: AdminUpdateStaff :execrows
update users set name = sqlc.arg('name'), role = sqlc.arg('role'), updated_at = now()
 where id = sqlc.arg('id');

-- name: AdminDisableStaff :execrows
update users set disabled_at = now(), updated_at = now()
 where id = sqlc.arg('id') and disabled_at is null;

-- name: AdminEnableStaff :execrows
-- Enabled again, and unlocked.
update users set disabled_at = null, failed_logins = 0, locked_until = null, updated_at = now()
 where id = sqlc.arg('id') and disabled_at is not null;

-- name: SetUserName :execrows
update users set name = sqlc.arg('name'), updated_at = now()
 where id = sqlc.arg('id');

-- name: GetUserPasswordHash :one
select password_hash from users where id = $1 and disabled_at is null;

-- name: SetUserPassword :execrows
-- A new password also unlocks the account.
update users set password_hash = sqlc.arg('password_hash'), failed_logins = 0, locked_until = null, updated_at = now()
 where id = sqlc.arg('id');

-- name: RecordFailedLogin :one
-- A wrong password or code. The one that makes max in a row locks the account until lock_until, and the count starts
-- again. Both sides of each case read the row as it was.
update users
   set failed_logins = case when failed_logins + 1 >= sqlc.arg('max')::int then 0 else failed_logins + 1 end,
       locked_until = case when failed_logins + 1 >= sqlc.arg('max')::int then sqlc.arg('lock_until')::timestamptz
                           else locked_until end
 where id = sqlc.arg('id')
returning locked_until;

-- name: AdminUnlockStaff :execrows
update users set failed_logins = 0, locked_until = null, updated_at = now()
 where id = sqlc.arg('id') and locked_until > sqlc.arg('now')::timestamptz;
