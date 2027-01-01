-- name: CreateEnquiry :one
-- A message from one of the website's forms, kept before any email about it is
-- sent, so nothing a visitor sends is lost if sending fails. The borough is
-- the postcode's, when postcodes.io found it; otherwise ''. Its status is
-- 'new', or 'spam' with the reason when the form filled the spam trap: kept,
-- so a person caught by mistake can be found.
insert into enquiries (kind, status, spam_reason, name, email, phone, postcode, borough, address, message, answers, source_page)
values (sqlc.arg(kind), sqlc.arg(status), sqlc.arg(spam_reason), sqlc.arg(name), sqlc.arg(email), sqlc.arg(phone), sqlc.arg(postcode),
        sqlc.arg(borough), sqlc.arg(address), sqlc.arg(message), sqlc.arg(answers), sqlc.arg(source_page))
returning id, number;

-- name: AddEnquiryFile :exec
-- A photo or video sent with an enquiry, kept privately under storage_key;
-- position is its place among the enquiry's files, from 0.
insert into enquiry_files (enquiry_id, storage_key, content_type, bytes, position)
values (sqlc.arg(enquiry_id), sqlc.arg(storage_key), sqlc.arg(content_type), sqlc.arg(bytes), sqlc.arg(position));

-- ---- The admin's inbox --------------------------------------------------------
-- AdminListEnquiries and AdminCountEnquiries take the same filter, written the
-- same way in both: a status (none: every enquiry but spam), a kind, a
-- borough, and a search. The search is a LIKE pattern for the customer's details, the message
-- and the answers (not the questions); the same pattern with no spaces for the
-- postcode; the last digits of a phone number; and a reference number.

-- name: AdminListEnquiries :many
-- One page of the inbox, newest first; with no limit, every enquiry the
-- filter matches (the CSV export).
select e.id, e.number, e.kind, e.status, e.name, e.email, e.phone, e.postcode, e.borough,
       e.message, e.answers, e.created_at, e.address, e.source_page, e.price_pence, e.price_sent_at, e.updated_at,
       (select count(*) from enquiry_files f where f.enquiry_id = e.id)::int as files
  from enquiries e
 where ((sqlc.narg('status')::text is null and e.status <> 'spam') or e.status = sqlc.narg('status')::text)
   and (sqlc.narg('kind')::text is null or e.kind = sqlc.narg('kind')::text)
   and (sqlc.narg('borough')::text is null or e.borough = sqlc.narg('borough')::text)
   and (sqlc.narg('pattern')::text is null
        or e.number = sqlc.narg('number')::bigint
        or e.name ilike sqlc.narg('pattern')::text
        or e.email ilike sqlc.narg('pattern')::text
        or e.address ilike sqlc.narg('pattern')::text
        or e.borough ilike sqlc.narg('pattern')::text
        or e.message ilike sqlc.narg('pattern')::text
        or replace(e.postcode, ' ', '') ilike sqlc.narg('compact')::text
        or right(regexp_replace(e.phone, '[^0-9]', '', 'g'), 10) like sqlc.narg('digits')::text
        or exists (select 1 from jsonb_array_elements(e.answers) a where a ->> 'a' ilike sqlc.narg('pattern')::text))
 order by e.created_at desc, e.number desc
 limit sqlc.narg('lim')::int offset sqlc.arg('off')::int;

-- name: AdminCountEnquiries :one
-- How many enquiries the inbox's filter matches, on every page.
select count(*)::int
  from enquiries e
 where ((sqlc.narg('status')::text is null and e.status <> 'spam') or e.status = sqlc.narg('status')::text)
   and (sqlc.narg('kind')::text is null or e.kind = sqlc.narg('kind')::text)
   and (sqlc.narg('borough')::text is null or e.borough = sqlc.narg('borough')::text)
   and (sqlc.narg('pattern')::text is null
        or e.number = sqlc.narg('number')::bigint
        or e.name ilike sqlc.narg('pattern')::text
        or e.email ilike sqlc.narg('pattern')::text
        or e.address ilike sqlc.narg('pattern')::text
        or e.borough ilike sqlc.narg('pattern')::text
        or e.message ilike sqlc.narg('pattern')::text
        or replace(e.postcode, ' ', '') ilike sqlc.narg('compact')::text
        or right(regexp_replace(e.phone, '[^0-9]', '', 'g'), 10) like sqlc.narg('digits')::text
        or exists (select 1 from jsonb_array_elements(e.answers) a where a ->> 'a' ilike sqlc.narg('pattern')::text));

-- name: AdminCountEnquiriesByStatus :many
-- How many enquiries of each status the inbox's other filters match, spam
-- too, for its status tabs.
select e.status, count(*)::int as n
  from enquiries e
 where (sqlc.narg('kind')::text is null or e.kind = sqlc.narg('kind')::text)
   and (sqlc.narg('borough')::text is null or e.borough = sqlc.narg('borough')::text)
   and (sqlc.narg('pattern')::text is null
        or e.number = sqlc.narg('number')::bigint
        or e.name ilike sqlc.narg('pattern')::text
        or e.email ilike sqlc.narg('pattern')::text
        or e.address ilike sqlc.narg('pattern')::text
        or e.borough ilike sqlc.narg('pattern')::text
        or e.message ilike sqlc.narg('pattern')::text
        or replace(e.postcode, ' ', '') ilike sqlc.narg('compact')::text
        or right(regexp_replace(e.phone, '[^0-9]', '', 'g'), 10) like sqlc.narg('digits')::text
        or exists (select 1 from jsonb_array_elements(e.answers) a where a ->> 'a' ilike sqlc.narg('pattern')::text))
 group by e.status;

-- name: AdminListEnquiryBoroughs :many
-- The boroughs the enquiries have, A to Z, for the inbox's borough filter.
select distinct borough from enquiries where borough <> '' order by borough;

-- name: AdminGetEnquiry :one
-- An enquiry by the number people use for it.
select id, number, kind, status, name, email, phone, postcode, address, borough, message, answers,
       source_page, spam_reason, price_pence, price_sent_at, created_at, updated_at
  from enquiries where number = $1;

-- name: AdminListEnquiryFiles :many
-- The photos and videos sent with an enquiry, in the order they came.
select id, storage_key, content_type, bytes, created_at
  from enquiry_files where enquiry_id = $1
 order by position, created_at, id;

-- name: AdminLockEnquiry :one
-- An enquiry's status, its row locked until the transaction ends, so two
-- changes to it can't cross.
select id, status from enquiries where number = $1 for update;

-- name: AdminSetEnquiryStatus :execrows
update enquiries set status = sqlc.arg('status'), updated_at = now()
 where id = sqlc.arg('id');

-- name: AdminListEnquiryNotes :many
-- The office's notes on an enquiry, oldest first, with who wrote each one:
-- their name, or their email when they have no name; empty when the account
-- has gone.
select n.id, n.body, n.created_at, coalesce(nullif(u.name, ''), u.email, '')::text as author
  from enquiry_notes n left join users u on u.id = n.user_id
 where n.enquiry_id = $1
 order by n.created_at, n.id;

-- name: AdminAddEnquiryNote :exec
insert into enquiry_notes (enquiry_id, user_id, body)
values (sqlc.arg('enquiry_id'), sqlc.narg('user_id'), sqlc.arg('body'));

-- name: AdminRecordPrice :execrows
-- The price the office emailed ("Email price"), when, and the status it
-- leaves the enquiry in.
update enquiries set price_pence = sqlc.arg('price_pence'), price_sent_at = now(),
       status = sqlc.arg('status'), updated_at = now()
 where id = sqlc.arg('id');

-- name: AdminDeleteEnquiry :execrows
-- Its files' rows, notes, emails and chats go with it. The files themselves
-- aren't in the database: the caller deletes them first.
delete from enquiries where id = $1;

-- name: AdminPricesWaiting :many
-- For the dashboard: the enquiries whose price went longest ago without a
-- booking, oldest first.
select number, kind, name, price_pence, price_sent_at
  from enquiries
 where status = 'price_sent'
 order by price_sent_at nulls last, created_at, number
 limit sqlc.arg('lim')::int;

-- name: AdminCountNewEnquiries :one
-- The enquiries waiting for the office, for the sidebar on every admin page.
select count(*)::int from enquiries where status = 'new';

-- name: LogEnquiryEmail :exec
-- An email about an enquiry, as it was sent, for the enquiry's history. A
-- form's email that couldn't be sent is pending, to be tried again at
-- next_attempt_at (emails.sql). An enquiry that isn't there (erased
-- meanwhile) keeps nothing.
insert into email_outbox (kind, to_addr, reply_to, subject, body_text, body_html, enquiry_id,
                          status, attempts, next_attempt_at, last_error, sent_at, sent_by)
select sqlc.arg('kind'), sqlc.arg('to_addr'), sqlc.arg('reply_to'), sqlc.arg('subject'), sqlc.arg('body_text'),
       sqlc.arg('body_html'), e.id, sqlc.arg('status'),
       case when sqlc.arg('status')::text = 'skipped' then 0 else 1 end,
       coalesce(sqlc.narg('next_attempt_at')::timestamptz, now()), sqlc.arg('last_error'),
       case when sqlc.arg('status')::text = 'sent' then now() end, sqlc.narg('sent_by')::uuid
  from enquiries e where e.number = sqlc.arg('number');

-- name: AdminListEnquiryEmails :many
-- An enquiry's emails, oldest first, with the name of who sent each, and for
-- one not sent yet its tries and when the next one is.
select o.id, o.kind, o.to_addr, o.subject, o.body_text, o.status, o.last_error, o.created_at,
       o.attempts, o.next_attempt_at, coalesce(u.name, '')::text as sent_by
  from email_outbox o
  join enquiries e on e.id = o.enquiry_id
  left join users u on u.id = o.sent_by
 where e.number = $1
 order by o.created_at;
