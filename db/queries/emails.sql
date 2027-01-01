-- The outbox as a sending log, and the second tries. Every email about an
-- enquiry is kept as it was sent (LogEnquiryEmail, enquiries.sql). A form's
-- email that couldn't be sent waits as pending, and the server's sender
-- (services.Outbox) tries it again at next_attempt_at until it goes, or the
-- tries run out and it's failed. Emails a person sends from the inbox (prices,
-- replies) aren't tried again: whoever sent one was told at once.

-- name: ClaimDueEmails :many
-- The pending emails whose time has come, oldest first, each taken for ten
-- minutes (its next try moved on), so another sender running meanwhile
-- leaves it alone.
update email_outbox o
   set next_attempt_at = now() + interval '10 minutes', updated_at = now()
 where o.id in (select d.id from email_outbox d
                 where d.status = 'pending' and d.next_attempt_at <= now()
                 order by d.next_attempt_at
                 limit sqlc.arg('lim')::int
                 for update skip locked)
returning o.id, o.kind, o.to_addr, o.reply_to, o.subject, o.body_html, o.attempts;

-- name: MarkEmailSent :exec
update email_outbox
   set status = 'sent', sent_at = now(), attempts = attempts + 1, last_error = '', updated_at = now()
 where id = $1 and status = 'pending';

-- name: MarkEmailNotSent :exec
-- A try that failed: pending again until next_attempt_at, or failed for good
-- when the tries have run out.
update email_outbox
   set status = sqlc.arg('status'), attempts = attempts + 1, last_error = sqlc.arg('last_error'),
       next_attempt_at = sqlc.arg('next_attempt_at'), updated_at = now()
 where id = sqlc.arg('id') and status = 'pending';

-- name: MarkEmailSkipped :exec
-- Emails were switched off on the server (MAIL_OFF) while it waited.
update email_outbox set status = 'skipped', updated_at = now() where id = $1 and status = 'pending';

-- name: AdminListEmails :many
-- The sending log, newest first: every email, or one status's and kind's, or
-- those to an address matching a pattern.
select o.id, o.kind, o.to_addr, o.subject, o.status, o.attempts, o.next_attempt_at, o.last_error, o.created_at,
       e.number, e.kind as enquiry_kind, coalesce(u.name, '')::text as sent_by
  from email_outbox o
  join enquiries e on e.id = o.enquiry_id
  left join users u on u.id = o.sent_by
 where (sqlc.narg('status')::text is null or o.status = sqlc.narg('status')::text)
   and (sqlc.narg('kind')::text is null or o.kind = sqlc.narg('kind')::text)
   and (sqlc.narg('pattern')::text is null or o.to_addr ilike sqlc.narg('pattern')::text)
 order by o.created_at desc, o.id
 limit sqlc.arg('lim')::int offset sqlc.arg('off')::int;

-- name: AdminCountEmails :one
select count(*)::int from email_outbox o
 where (sqlc.narg('status')::text is null or o.status = sqlc.narg('status')::text)
   and (sqlc.narg('kind')::text is null or o.kind = sqlc.narg('kind')::text)
   and (sqlc.narg('pattern')::text is null or o.to_addr ilike sqlc.narg('pattern')::text);

-- name: AdminUnsentEmails :one
-- For the dashboard: the forms' emails waiting to be tried again, and those
-- that couldn't be sent at all in the last week.
select count(*) filter (where status = 'pending')::int as waiting,
       count(*) filter (where status = 'failed' and updated_at > now() - interval '7 days')::int as failed
  from email_outbox
 where kind in ('office', 'confirmation');

-- name: AdminRetryEmail :one
-- A form's email that wasn't sent, tried again at the sender's next round,
-- from the enquiry's page or the sending log.
update email_outbox o
   set status = 'pending', next_attempt_at = now(), updated_at = now()
  from enquiries e
 where o.id = sqlc.arg('id') and e.id = o.enquiry_id and e.number = sqlc.arg('number')
   and o.status in ('pending', 'failed') and o.kind in ('office', 'confirmation')
returning o.kind;
