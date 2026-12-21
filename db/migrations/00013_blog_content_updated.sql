-- When a post's content last changed: its title, summary, text (what a reader
-- gets from it, not its markup), cover image, or the title and description
-- search engines show. updated_at moves on every save; the sitemap's lastmod
-- and the post's dateModified use this instead. The import sets it from
-- WordPress's modified date, which is in updated_at for the posts moved so far.

-- +goose Up
alter table blog_posts add column content_updated_at timestamptz;
update blog_posts set content_updated_at = updated_at;
alter table blog_posts alter column content_updated_at set not null,
                       alter column content_updated_at set default now();

-- +goose Down
alter table blog_posts drop column content_updated_at;
