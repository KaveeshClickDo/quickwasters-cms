-- The blog: categories, posts, and the images uploaded for them. Addresses are
-- today's: /blog/, /post-slug/ and /category/category-slug/.

-- +goose Up
create table blog_categories (
    id               uuid primary key default gen_random_uuid(),
    name             text not null constraint blog_categories_name_key unique,
    slug             text not null constraint blog_categories_slug_key unique,
    description      text not null default '',
    seo_title        text not null default '',
    meta_description text not null default '',
    created_at       timestamptz not null default now(),
    updated_at       timestamptz not null default now()
);

create table blog_posts (
    id               uuid primary key default gen_random_uuid(),
    slug             text not null constraint blog_posts_slug_key unique,
    title            text not null,
    summary          text not null default '',
    -- HTML, cleaned when saved.
    content          text not null default '',
    status           text not null default 'draft' check (status in ('draft', 'published')),
    -- The post's date: shown on the page and used for the order. Required once
    -- published; a future date keeps the post hidden until then.
    published_at     timestamptz,
    -- The main category, shown with the post. Others are in blog_post_categories.
    category_id      uuid not null references blog_categories on delete restrict,
    cover_image_url  text not null default '',
    cover_image_alt  text not null default '',
    -- A byline, not an account, so it stays when someone leaves.
    author_name      text not null default '',
    seo_title        text not null default '',
    meta_description text not null default '',
    canonical_url    text not null default '',
    -- "Hide from Google": a noindex tag, and left out of the sitemap.
    noindex          boolean not null default false,
    -- The image shown when the post is shared; the cover image when empty.
    share_image_url  text not null default '',
    -- JSON-LD pasted in the editor, until the CMS writes the schema itself.
    structured_data  jsonb,
    created_at       timestamptz not null default now(),
    updated_at       timestamptz not null default now(),
    constraint blog_posts_published_has_date check (status = 'draft' or published_at is not null)
);
create index blog_posts_category_id_idx on blog_posts (category_id);
create index blog_posts_listing_idx on blog_posts (published_at desc) where status = 'published';

-- A post's further categories: WordPress lets a post sit in several, and each
-- category page lists all of its posts.
create table blog_post_categories (
    post_id     uuid not null references blog_posts on delete cascade,
    category_id uuid not null references blog_categories on delete restrict,
    primary key (post_id, category_id)
);
create index blog_post_categories_category_id_idx on blog_post_categories (category_id);

-- Images uploaded to the CMS for posts and the gallery. They are public files.
create table media (
    id           uuid primary key default gen_random_uuid(),
    storage_key  text not null constraint media_storage_key_key unique,
    content_type text not null,
    bytes        bigint not null,
    width        integer not null,
    height       integer not null,
    alt          text not null default '',
    -- The post it was uploaded for, so deleting the post can delete its images.
    post_id      uuid references blog_posts on delete set null,
    uploaded_by  uuid references users on delete set null,
    created_at   timestamptz not null default now()
);
create index media_post_id_idx on media (post_id);

-- +goose Down
drop table media;
drop table blog_post_categories;
drop table blog_posts;
drop table blog_categories;
