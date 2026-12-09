-- What staff can change in the admin: one row. Facts such as phone numbers and
-- opening hours are not here: they are written in the website's pages.

-- +goose Up
create table settings (
    id                     smallint primary key default 1 check (id = 1),
    -- Addresses that get the office copy of every enquiry.
    enquiry_to             text[] not null default '{}',
    chat_enabled           boolean not null default false,
    -- The AI chat's spending limit for a calendar month, in US cents (the AI
    -- provider bills in dollars).
    chat_monthly_cap_cents integer not null default 0 check (chat_monthly_cap_cents >= 0),
    -- robots.txt: whether AI search crawlers and AI training crawlers may come
    -- in. Both start allowed, as on today's site.
    ai_search_crawlers     boolean not null default true,
    ai_training_crawlers   boolean not null default true,
    -- The website's availability bar, hidden after availability_until.
    availability_text      text not null default '',
    availability_until     timestamptz,
    -- Enquiries, their photos and chats older than this are deleted
    -- automatically. Null until the period is agreed: nothing is deleted.
    retention_months       smallint check (retention_months > 0),
    updated_at             timestamptz not null default now(),
    updated_by             uuid references users on delete set null
);
insert into settings default values;

-- +goose Down
drop table settings;
