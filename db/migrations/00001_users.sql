-- Staff accounts and what keeps them safe. Customers have no accounts: their
-- details are kept with their enquiries (00005).

-- +goose Up
create table users (
    id              uuid primary key default gen_random_uuid(),
    email           text not null,
    name            text not null default '',
    role            text not null check (role in ('owner', 'office', 'writer', 'crew')),
    -- bcrypt. Empty until the person sets a password from an invite link.
    password_hash   text not null default '',
    -- Two-step login. The secret is encrypted with a key from the server's
    -- settings, so a copy of the database alone can't make codes.
    totp_secret     text not null default '',
    totp_enabled_at timestamptz,
    failed_logins   integer not null default 0,
    locked_until    timestamptz,
    -- A disabled account can't sign in, and its session ends.
    disabled_at     timestamptz,
    last_login_at   timestamptz,
    created_at      timestamptz not null default now(),
    updated_at      timestamptz not null default now()
);
create unique index users_email_key on users (lower(email));

-- Single-use links sent by email. Only a hash is kept: the token itself is
-- only in the email.
create table user_tokens (
    token_hash bytea primary key,
    user_id    uuid not null references users on delete cascade,
    purpose    text not null check (purpose in ('invite', 'reset')),
    expires_at timestamptz not null,
    used_at    timestamptz,
    created_at timestamptz not null default now()
);
create index user_tokens_user_id_idx on user_tokens (user_id);

-- Backup codes for two-step login, each usable once.
create table recovery_codes (
    user_id    uuid not null references users on delete cascade,
    code_hash  bytea not null,
    used_at    timestamptz,
    created_at timestamptz not null default now(),
    primary key (user_id, code_hash)
);

-- Signed-in devices. The cookie holds a random value and only its hash is
-- kept here, so deleting a row signs that device out at once.
create table sessions (
    id_hash      bytea primary key,
    user_id      uuid not null references users on delete cascade,
    created_at   timestamptz not null default now(),
    last_seen_at timestamptz not null default now(),
    expires_at   timestamptz not null,
    -- When the second step of the sign-in was passed.
    mfa_at       timestamptz,
    ip           inet,
    user_agent   text not null default ''
);
create index sessions_user_id_idx on sessions (user_id);
create index sessions_expires_at_idx on sessions (expires_at);

-- Who changed what. Never customer details: an enquiry is named by its number.
create table audit_log (
    id           bigint generated always as identity primary key,
    at           timestamptz not null default now(),
    user_id      uuid references users on delete set null,
    -- For example post.publish, enquiry.erase or user.disable.
    action       text not null,
    subject_type text not null default '',
    subject_id   text not null default '',
    summary      text not null default '',
    ip           inet
);
create index audit_log_at_idx on audit_log (at desc);
create index audit_log_subject_idx on audit_log (subject_type, subject_id);

-- +goose Down
drop table audit_log;
drop table sessions;
drop table recovery_codes;
drop table user_tokens;
drop table users;
