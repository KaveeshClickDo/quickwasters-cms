-- Old addresses and where they go now. The CMS looks here when nginx has no
-- file for an address.

-- +goose Up
create table redirects (
    id          uuid primary key default gen_random_uuid(),
    -- A path on this site with its query string, if it has one, matched
    -- exactly: /old-page/ or /?page_id=155.
    from_path   text not null constraint redirects_from_path_key unique check (from_path like '/%'),
    -- A path on this site or a full address. Empty when the page is gone (410).
    to_url      text not null default '',
    status      smallint not null default 301 check (status in (301, 302, 410)),
    enabled     boolean not null default true,
    hits        bigint not null default 0,
    last_hit_at timestamptz,
    note        text not null default '',
    created_at  timestamptz not null default now(),
    updated_at  timestamptz not null default now(),
    constraint redirects_target check ((status = 410) = (to_url = ''))
);

-- +goose Down
drop table redirects;
