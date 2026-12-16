-- The change log (audit_log, 00001_users.sql): who changed what in the admin. Never customer details: an enquiry is
-- named by its number.

-- name: CreateAuditEntry :exec
insert into audit_log (user_id, action, subject_type, subject_id, summary, ip)
values (sqlc.narg('user_id'), sqlc.arg('action'), sqlc.arg('subject_type'), sqlc.arg('subject_id'),
        sqlc.arg('summary'), sqlc.narg('ip'));

-- name: AdminListAuditEntries :many
-- One page of the log, newest first: one person's changes or everyone's, of one kind (the part of the action before
-- the dot) or every kind. The person is named while their account is there.
select a.id, a.at, a.user_id, coalesce(u.name, '')::text as user_name, coalesce(u.email, '')::text as user_email,
       a.action, a.subject_type, a.subject_id, a.summary, a.ip
  from audit_log a
  left join users u on u.id = a.user_id
 where (sqlc.narg('user_id')::uuid is null or a.user_id = sqlc.narg('user_id')::uuid)
   and (sqlc.narg('kind')::text is null or split_part(a.action, '.', 1) = sqlc.narg('kind')::text)
 order by a.at desc, a.id desc
 limit sqlc.arg('lim')::int offset sqlc.arg('off')::int;

-- name: AdminCountAuditEntries :one
-- How many changes the log's filter matches, on every page.
select count(*)::int
  from audit_log a
 where (sqlc.narg('user_id')::uuid is null or a.user_id = sqlc.narg('user_id')::uuid)
   and (sqlc.narg('kind')::text is null or split_part(a.action, '.', 1) = sqlc.narg('kind')::text);
