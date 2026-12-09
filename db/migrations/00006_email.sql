-- Every email the CMS sends is saved here first, sent by a background worker
-- and retried if sending fails. The table is also the sending log.

-- +goose Up
create table email_outbox (
    id              uuid primary key default gen_random_uuid(),
    -- What the email is: quote_office, quote_customer, price, password_reset...
    kind            text not null,
    to_addr         text not null,
    reply_to        text not null default '',
    subject         text not null,
    body_text       text not null,
    body_html       text not null default '',
    -- The enquiry it's about. Erasing the enquiry deletes its emails.
    enquiry_id      uuid references enquiries on delete cascade,
    status          text not null default 'pending' check (status in ('pending', 'sent', 'failed')),
    attempts        integer not null default 0,
    next_attempt_at timestamptz not null default now(),
    last_error      text not null default '',
    sent_at         timestamptz,
    -- The email service's ID for the message.
    provider_id     text not null default '',
    created_at      timestamptz not null default now(),
    updated_at      timestamptz not null default now()
);
create index email_outbox_due_idx on email_outbox (next_attempt_at) where status = 'pending';
create index email_outbox_enquiry_id_idx on email_outbox (enquiry_id);

-- +goose Down
drop table email_outbox;
