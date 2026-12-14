-- name: CreateEnquiry :one
-- A message from one of the website's forms, kept before any email about it is
-- sent, so nothing a visitor sends is lost if sending fails.
insert into enquiries (kind, name, email, phone, postcode, address, message, answers, source_page)
values (sqlc.arg(kind), sqlc.arg(name), sqlc.arg(email), sqlc.arg(phone), sqlc.arg(postcode), sqlc.arg(address),
        sqlc.arg(message), sqlc.arg(answers), sqlc.arg(source_page))
returning id, number;

-- name: AddEnquiryFile :exec
-- A photo or video sent with an enquiry, kept privately under storage_key.
insert into enquiry_files (enquiry_id, storage_key, content_type, bytes)
values (sqlc.arg(enquiry_id), sqlc.arg(storage_key), sqlc.arg(content_type), sqlc.arg(bytes));
