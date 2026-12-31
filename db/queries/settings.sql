-- The settings staff change in the admin (settings, one row).

-- name: GetSettings :one
select s.enquiry_to, s.ai_search_crawlers, s.ai_training_crawlers, s.updated_at,
       coalesce(u.name, '')::text as updated_by
  from settings s
  left join users u on u.id = s.updated_by;

-- name: GetOfficeEmails :one
-- Where the forms' emails go; empty: the server's address.
select enquiry_to from settings;

-- name: SetOfficeEmails :exec
update settings
   set enquiry_to = sqlc.arg('emails')::text[], updated_at = now(), updated_by = sqlc.narg('updated_by')::uuid;

-- name: GetAISwitches :one
-- Whether robots.txt lets AI search engines and AI training crawlers in.
select ai_search_crawlers, ai_training_crawlers from settings;

-- name: SetAISwitches :exec
update settings
   set ai_search_crawlers = sqlc.arg('ai_search'), ai_training_crawlers = sqlc.arg('ai_training'), updated_at = now(),
       updated_by = sqlc.narg('updated_by')::uuid;

-- name: GetAvailability :one
-- The availability bar: its words and when it ends. No words: no bar.
select availability_text, availability_until from settings;

-- name: SetAvailability :exec
-- The bar's words and end; none take it down.
update settings
   set availability_text = sqlc.arg('text'), availability_until = sqlc.narg('until')::timestamptz, updated_at = now(),
       updated_by = sqlc.narg('updated_by')::uuid;
