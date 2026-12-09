-- The AI chat: conversations, their messages, and the approved text the
-- assistant answers from.

-- +goose Up
create table chats (
    id            uuid primary key default gen_random_uuid(),
    -- The lead the chat produced. Erasing that enquiry deletes the chat.
    enquiry_id    uuid references enquiries on delete cascade,
    -- The page the chat was started on (a path).
    page          text not null default '',
    input_tokens  integer not null default 0,
    output_tokens integer not null default 0,
    -- What the chat cost, in millionths of a US dollar, for the monthly limit.
    cost_micros   bigint not null default 0,
    created_at    timestamptz not null default now(),
    updated_at    timestamptz not null default now()
);
create index chats_created_at_idx on chats (created_at);
create index chats_enquiry_id_idx on chats (enquiry_id);

create table chat_messages (
    id         bigint generated always as identity primary key,
    chat_id    uuid not null references chats on delete cascade,
    role       text not null check (role in ('visitor', 'assistant')),
    body       text not null,
    created_at timestamptz not null default now()
);
create index chat_messages_chat_id_idx on chat_messages (chat_id, id);

-- Text the office has approved for the assistant to answer from.
create table chat_answers (
    id         uuid primary key default gen_random_uuid(),
    topic      text not null,
    answer     text not null,
    enabled    boolean not null default true,
    sort       integer not null default 0,
    updated_by uuid references users on delete set null,
    created_at timestamptz not null default now(),
    updated_at timestamptz not null default now()
);

-- +goose Down
drop table chat_answers;
drop table chat_messages;
drop table chats;
