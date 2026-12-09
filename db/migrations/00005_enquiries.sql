-- What customers send: quotes, contact messages, data requests, chat leads and
-- trade enquiries, with their photos and the office's notes. Customer details
-- are kept only here. Erasing a customer deletes their enquiries, and the rows
-- that belong to them go too (their emails and chats as well: 00006, 00007).

-- +goose Up
create table enquiries (
    id            uuid primary key default gen_random_uuid(),
    -- The number people use: "enquiry 1042".
    number        bigint generated always as identity constraint enquiries_number_key unique,
    kind          text not null check (kind in ('quote', 'contact', 'data_request', 'chat', 'trade')),
    status        text not null default 'new' check (status in ('new', 'price_sent', 'booked', 'done', 'spam')),
    name          text not null default '',
    email         text not null default '',
    phone         text not null default '',
    postcode      text not null default '',
    address       text not null default '',
    -- Found from the postcode.
    borough       text not null default '',
    message       text not null default '',
    -- Every other answer from the form, in the form's order:
    -- [{"q": "Where is the waste?", "a": "Garden"}]. A list, because JSON
    -- objects in PostgreSQL don't keep their order.
    answers       jsonb not null default '[]',
    -- The page the form was sent from (a path).
    source_page   text not null default '',
    -- Why it was marked as spam.
    spam_reason   text not null default '',
    -- The price sent with "Email price", in pence.
    price_pence   integer check (price_pence >= 0),
    price_sent_at timestamptz,
    created_at    timestamptz not null default now(),
    updated_at    timestamptz not null default now()
);
create index enquiries_inbox_idx on enquiries (status, created_at desc);
create index enquiries_created_at_idx on enquiries (created_at);
create index enquiries_email_idx on enquiries (lower(email));

-- Photos sent with an enquiry. Private: kept outside the web folder under a
-- random name and shown only to signed-in staff. The rows go with their
-- enquiry but the files don't, so whatever deletes an enquiry collects the
-- storage keys first and deletes the files.
create table enquiry_files (
    id           uuid primary key default gen_random_uuid(),
    enquiry_id   uuid not null references enquiries on delete cascade,
    storage_key  text not null constraint enquiry_files_storage_key_key unique,
    content_type text not null,
    bytes        bigint not null,
    width        integer not null default 0,
    height       integer not null default 0,
    created_at   timestamptz not null default now()
);
create index enquiry_files_enquiry_id_idx on enquiry_files (enquiry_id);

-- The office's notes on an enquiry.
create table enquiry_notes (
    id         bigint generated always as identity primary key,
    enquiry_id uuid not null references enquiries on delete cascade,
    user_id    uuid references users on delete set null,
    body       text not null,
    created_at timestamptz not null default now()
);
create index enquiry_notes_enquiry_id_idx on enquiry_notes (enquiry_id);

-- +goose Down
drop table enquiry_notes;
drop table enquiry_files;
drop table enquiries;
