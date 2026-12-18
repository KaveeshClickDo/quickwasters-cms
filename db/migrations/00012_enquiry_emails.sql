-- The emails about an enquiry are kept in the outbox as they're sent, for the
-- enquiry's history: kind is office (every answer, to the office's inbox),
-- confirmation (the customer's copy), price or reply. sent_by is the staff
-- member who sent a price or a reply; there is none for the emails a form
-- sends. An email not sent because emails are switched off on the server
-- (MAIL_OFF) is kept as skipped.

-- +goose Up
alter table email_outbox add column sent_by uuid references users on delete set null;
alter table email_outbox drop constraint email_outbox_status_check;
alter table email_outbox add constraint email_outbox_status_check
    check (status in ('pending', 'sent', 'failed', 'skipped'));

-- +goose Down
delete from email_outbox where status = 'skipped';
alter table email_outbox drop constraint email_outbox_status_check;
alter table email_outbox add constraint email_outbox_status_check
    check (status in ('pending', 'sent', 'failed'));
alter table email_outbox drop column sent_by;
