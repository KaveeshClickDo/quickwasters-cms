-- The public blog shows only published posts whose date has come.

-- name: ListBlogs :many
-- The /blog/ and /category/{slug}/ pages: newest first, optionally one
-- category (a post's main category or one of its others).
select b.id, b.title, b.slug, b.summary, b.cover_image_url,
       coalesce(b.published_at, b.created_at) as published_at,
       c.id as category_id, c.name as category_name, c.slug as category_slug
  from blog_posts b
  join blog_categories c on c.id = b.category_id
 where b.status = 'published' and b.published_at <= now()
   and (sqlc.narg('category_id')::uuid is null
        or b.category_id = sqlc.narg('category_id')::uuid
        or exists (select 1 from blog_post_categories pc
                    where pc.post_id = b.id and pc.category_id = sqlc.narg('category_id')::uuid))
 order by b.published_at desc, b.id
 limit sqlc.arg('limit')::int offset sqlc.arg('offset')::int;

-- name: CountBlogs :one
select count(*)
  from blog_posts b
 where b.status = 'published' and b.published_at <= now()
   and (sqlc.narg('category_id')::uuid is null
        or b.category_id = sqlc.narg('category_id')::uuid
        or exists (select 1 from blog_post_categories pc
                    where pc.post_id = b.id and pc.category_id = sqlc.narg('category_id')::uuid));

-- name: SearchBlogs :many
-- The blog's search (/blog/?s=): published posts whose title, summary or text
-- (without its tags) holds every word. patterns are lower-case "%word%", with
-- the words' own wildcards escaped. Newest first.
select b.id, b.title, b.slug, b.summary, b.cover_image_url,
       coalesce(b.published_at, b.created_at) as published_at,
       c.id as category_id, c.name as category_name, c.slug as category_slug
  from blog_posts b
  join blog_categories c on c.id = b.category_id
 where b.status = 'published' and b.published_at <= now()
   and lower(b.title || ' ' || b.summary || ' ' || regexp_replace(b.content, '<[^>]*>', ' ', 'g'))
       like all (sqlc.arg('patterns')::text[])
 order by b.published_at desc, b.id
 limit sqlc.arg('limit')::int offset sqlc.arg('offset')::int;

-- name: CountSearchBlogs :one
select count(*)
  from blog_posts b
 where b.status = 'published' and b.published_at <= now()
   and lower(b.title || ' ' || b.summary || ' ' || regexp_replace(b.content, '<[^>]*>', ' ', 'g'))
       like all (sqlc.arg('patterns')::text[]);

-- name: GetBlogBySlug :one
select b.id, b.title, b.slug, b.summary, b.content, b.cover_image_url, b.cover_image_alt,
       b.seo_title, b.meta_description, b.canonical_url, b.noindex, b.structured_data,
       coalesce(b.published_at, b.created_at) as published_at,
       greatest(b.content_updated_at, coalesce(b.published_at, b.created_at))::timestamptz as modified_at,
       c.id as category_id, c.name as category_name, c.slug as category_slug
  from blog_posts b
  join blog_categories c on c.id = b.category_id
 where b.slug = $1 and b.status = 'published' and b.published_at <= now();

-- name: GetBlogForPreview :one
-- A post as its page shows it, whatever its status: for the admin's preview.
select b.id, b.title, b.slug, b.summary, b.content, b.cover_image_url, b.cover_image_alt,
       b.seo_title, b.meta_description, b.canonical_url, b.noindex, b.structured_data,
       coalesce(b.published_at, b.created_at) as published_at,
       greatest(b.content_updated_at, coalesce(b.published_at, b.created_at))::timestamptz as modified_at,
       c.id as category_id, c.name as category_name, c.slug as category_slug
  from blog_posts b
  join blog_categories c on c.id = b.category_id
 where b.id = $1;

-- name: ListBlogsGoneOut :many
-- The scheduled posts whose time came after one moment, up to another, with
-- their categories. A post went out by itself only if it was last saved
-- before its time: one published with a date just gone was on the site from
-- that save, which emptied the cache and told the search engines.
select b.slug,
       array(select c.slug from blog_categories c
              where c.id = b.category_id
                 or c.id in (select pc.category_id from blog_post_categories pc where pc.post_id = b.id)
              order by c.slug)::text[] as category_slugs
  from blog_posts b
 where b.status = 'published' and b.published_at > sqlc.arg('after') and b.published_at <= sqlc.arg('up_to')
   and b.updated_at < b.published_at
 order by b.published_at, b.id;

-- name: ListBlogSitemapEntries :many
-- Posts hidden from Google stay out of the sitemap. A post's lastmod is when
-- its content last changed, or when it went out if that's later.
select slug, greatest(content_updated_at, published_at)::timestamptz as last_mod
  from blog_posts
 where status = 'published' and published_at <= now() and not noindex
 order by published_at desc, id;

-- name: CoverFiles :many
-- The posts' covers that are files of the website (moved from WordPress), for
-- tools/cover-copies.
select distinct cover_image_url::text
  from blog_posts
 where cover_image_url like '/%'
 order by 1;
