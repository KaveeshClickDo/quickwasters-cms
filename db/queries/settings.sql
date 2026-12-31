-- The settings staff change in the admin (settings, one row).

-- name: GetSettings :one
select s.enquiry_to, s.updated_at, coalesce(u.name, '')::text as updated_by
  from settings s
  left join users u on u.id = s.updated_by;

-- name: GetOfficeEmails :one
-- Where the forms' emails go; empty: the server's address.
select enquiry_to from settings;

-- name: SetOfficeEmails :exec
update settings
   set enquiry_to = sqlc.arg('emails')::text[], updated_at = now(), updated_by = sqlc.narg('updated_by')::uuid;
