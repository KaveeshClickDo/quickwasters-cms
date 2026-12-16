-- Links sent by email to set a password (00001_users.sql): an invite or a reset. Only the token's SHA-256 is kept;
-- the token itself is only in the email.

-- name: CreateUserToken :exec
insert into user_tokens (token_hash, user_id, purpose, expires_at)
values (sqlc.arg('token_hash'), sqlc.arg('user_id'), sqlc.arg('purpose'), sqlc.arg('expires_at'));

-- name: DeleteUserTokens :exec
-- An account's unused links of one kind: a new one replaces them, and disabling the account ends them.
delete from user_tokens
 where user_id = sqlc.arg('user_id') and purpose = sqlc.arg('purpose') and used_at is null;

-- name: DeleteExpiredUserTokens :exec
delete from user_tokens where expires_at <= sqlc.arg('now')::timestamptz;

-- name: AdminListOpenInvites :many
-- When each account's newest unused invite ends.
select user_id, max(expires_at)::timestamptz as expires_at
  from user_tokens
 where purpose = 'invite' and used_at is null
 group by user_id;

-- name: GetUserToken :one
-- A link that can still be used, with its account, which mustn't be disabled.
select u.id, u.name, u.email, u.role, t.expires_at
  from user_tokens t
  join users u on u.id = t.user_id
 where t.token_hash = sqlc.arg('token_hash') and t.purpose = sqlc.arg('purpose')
   and t.used_at is null and t.expires_at > sqlc.arg('now')::timestamptz
   and u.disabled_at is null;

-- name: UseUserToken :one
-- Uses a link: marked used, so it works once, even with two tries at the same moment.
update user_tokens t
   set used_at = sqlc.arg('now')::timestamptz
  from users u
 where t.token_hash = sqlc.arg('token_hash') and t.purpose = sqlc.arg('purpose')
   and t.used_at is null and t.expires_at > sqlc.arg('now')::timestamptz
   and u.id = t.user_id and u.disabled_at is null
returning t.user_id;
