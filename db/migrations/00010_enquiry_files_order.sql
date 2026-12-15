-- The order a customer's photos and videos came in, so the inbox shows them
-- that way. The rows of one enquiry are written in one transaction, so their
-- created_at is the same and can't tell them apart.

-- +goose Up
alter table enquiry_files add column position smallint not null default 0 check (position >= 0);

-- +goose Down
alter table enquiry_files drop column position;
