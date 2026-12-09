-- Before-and-after photos of jobs. Crew upload them from a phone as drafts,
-- and the office checks each one before publishing it on the gallery page.

-- +goose Up
create table gallery_items (
    id              uuid primary key default gen_random_uuid(),
    title           text not null default '',
    area            text not null default '',
    before_media_id uuid references media on delete restrict,
    after_media_id  uuid not null references media on delete restrict,
    status          text not null default 'draft' check (status in ('draft', 'published')),
    published_at    timestamptz,
    uploaded_by     uuid references users on delete set null,
    created_at      timestamptz not null default now(),
    updated_at      timestamptz not null default now(),
    constraint gallery_items_published_has_date check (status = 'draft' or published_at is not null)
);
create index gallery_items_listing_idx on gallery_items (published_at desc) where status = 'published';

-- +goose Down
drop table gallery_items;
