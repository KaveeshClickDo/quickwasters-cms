-- Two-step login (00001_users.sql, 00011_two_step.sql): the account's secret for its authenticator app, encrypted
-- with the server's key; the last code's time step; and its recovery codes, kept as hashes.

-- name: GetTwoStep :one
select u.totp_secret, u.totp_enabled_at, u.totp_last_step, u.locked_until,
       (select count(*) from recovery_codes c where c.user_id = u.id and c.used_at is null)::int as recovery_left
  from users u
 where u.id = $1 and u.disabled_at is null;

-- name: SetPendingTOTPSecret :execrows
-- The secret for an account setting up two-step login; one that has it on keeps its own.
update users set totp_secret = sqlc.arg('secret'), updated_at = now()
 where id = sqlc.arg('id') and totp_enabled_at is null;

-- name: EnableTOTP :execrows
update users set totp_enabled_at = sqlc.arg('now')::timestamptz, totp_last_step = sqlc.arg('step'), updated_at = now()
 where id = sqlc.arg('id') and totp_enabled_at is null and totp_secret <> '';

-- name: UseTOTPStep :execrows
-- A code's time step, once: only a later step than the last one used.
update users set totp_last_step = sqlc.arg('step')
 where id = sqlc.arg('id') and totp_enabled_at is not null and totp_last_step < sqlc.arg('step');

-- name: ResetTOTP :execrows
-- The owner's reset, or create-admin's: two-step login is set up again at the next sign-in.
update users set totp_secret = '', totp_enabled_at = null, totp_last_step = 0, updated_at = now()
 where id = $1;

-- name: PassSecondStep :exec
-- The sign-in is complete: the session has passed the second step, it's the account's last sign-in, and the
-- account's wrong tries are forgotten.
with s as (
    update sessions set mfa_at = sqlc.arg('now')::timestamptz
     where id_hash = sqlc.arg('id_hash')
    returning user_id
)
update users set last_login_at = sqlc.arg('now')::timestamptz, failed_logins = 0
 where id = (select user_id from s);

-- name: DeleteRecoveryCodes :exec
delete from recovery_codes where user_id = $1;

-- name: AddRecoveryCode :exec
insert into recovery_codes (user_id, code_hash) values (sqlc.arg('user_id'), sqlc.arg('code_hash'));

-- name: UseRecoveryCode :execrows
-- A recovery code, once.
update recovery_codes set used_at = sqlc.arg('now')::timestamptz
 where user_id = sqlc.arg('user_id') and code_hash = sqlc.arg('code_hash') and used_at is null;
