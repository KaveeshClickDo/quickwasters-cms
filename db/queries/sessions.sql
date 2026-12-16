-- Signed-in devices (00001_users.sql). The cookie holds a random key; only its SHA-256 is kept here.

-- name: CreateSession :exec
-- A sign-in: the account's last sign-in, and its wrong tries forgotten.
with s as (
    insert into sessions (id_hash, user_id, expires_at, ip, user_agent)
    values (sqlc.arg('id_hash'), sqlc.arg('user_id'), sqlc.arg('expires_at'), sqlc.narg('ip'), sqlc.arg('user_agent'))
    returning user_id
)
update users set last_login_at = now(), failed_logins = 0 where id = (select user_id from s);

-- name: GetSessionUser :one
-- The session and its account, while the session lasts and the account isn't disabled.
select u.id, u.name, u.email, u.role, s.last_seen_at, s.mfa_at
  from sessions s
  join users u on u.id = s.user_id
 where s.id_hash = sqlc.arg('id_hash')
   and s.expires_at > sqlc.arg('now')::timestamptz
   and u.disabled_at is null;

-- name: TouchSession :exec
update sessions
   set last_seen_at = sqlc.arg('now')::timestamptz
 where id_hash = sqlc.arg('id_hash');

-- name: DeleteSession :exec
delete from sessions where id_hash = sqlc.arg('id_hash');

-- name: DeleteUserSessions :exec
-- Signs an account out everywhere but on the device given (an empty hash: everywhere).
delete from sessions
 where user_id = sqlc.arg('user_id')
   and id_hash <> sqlc.arg('keep')::bytea;

-- name: ListUserSessions :many
-- An account's signed-in devices, the latest used first.
select id_hash, created_at, last_seen_at, ip, user_agent
  from sessions
 where user_id = sqlc.arg('user_id') and expires_at > sqlc.arg('now')::timestamptz
 order by last_seen_at desc, created_at desc;

-- name: DeleteExpiredSessions :execrows
delete from sessions where expires_at <= sqlc.arg('now')::timestamptz;
