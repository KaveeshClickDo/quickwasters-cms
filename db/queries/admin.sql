-- Admin. Every update sets updated_at; inserts get it from the column default.

-- name: AdminCounts :one
-- The dashboard's numbers: the enquiries waiting at each step, and the blog's
-- posts by status (a published post dated to come is scheduled).
select (select count(*) from enquiries where status = 'new')::bigint as new_enquiries,
       (select count(*) from enquiries where status = 'price_sent')::bigint as prices_waiting,
       (select count(*) from enquiries where status = 'booked')::bigint as booked,
       (select count(*) from blog_posts where status = 'draft')::bigint as drafts,
       (select count(*) from blog_posts where status = 'published' and published_at > now())::bigint as scheduled,
       (select count(*) from blog_posts where status = 'published' and published_at <= now())::bigint as published;

-- ---- Blog categories --------------------------------------------------------

-- name: AdminListBlogCategories :many
select c.id, c.name, c.slug, c.description, c.updated_at,
       ((select count(*) from blog_posts b where b.category_id = c.id)
        + (select count(*) from blog_post_categories pc where pc.category_id = c.id))::bigint as blog_count
  from blog_categories c
 order by c.name;

-- name: AdminGetBlogCategory :one
select id, name, slug, description
  from blog_categories where id = $1;

-- name: AdminCreateBlogCategory :one
insert into blog_categories (name, slug, description)
values (sqlc.arg('name'), sqlc.arg('slug'), sqlc.arg('description'))
returning id;

-- name: AdminUpdateBlogCategory :execrows
update blog_categories set name = sqlc.arg('name'), slug = sqlc.arg('slug'),
       description = sqlc.arg('description'), updated_at = now()
 where id = sqlc.arg('id');

-- name: AdminBlogCategoryUses :one
-- Posts in the category, as their main category or another one.
select ((select count(*) from blog_posts b where b.category_id = sqlc.arg('id')::uuid)
        + (select count(*) from blog_post_categories pc where pc.category_id = sqlc.arg('id')::uuid))::bigint;

-- name: AdminDeleteBlogCategory :execrows
-- The service refuses while posts use the category, and so do the foreign keys.
delete from blog_categories where id = $1;

-- name: AdminBlogCategorySlugTaken :one
select exists (select 1 from blog_categories
                where slug = sqlc.arg('slug')
                  and (sqlc.narg('exclude_id')::uuid is null or id <> sqlc.narg('exclude_id')::uuid));

-- ---- Blog posts --------------------------------------------------------------

-- name: AdminListBlogs :many
select b.id, b.title, b.slug, b.cover_image_url, b.created_at, b.updated_at, c.name as category_name, b.category_id,
       (b.seo_title <> '' and b.meta_description <> '')::bool as has_seo, b.status, b.published_at,
       coalesce(b.status = 'published' and b.published_at > now(), false)::bool as scheduled
  from blog_posts b join blog_categories c on c.id = b.category_id
 order by b.created_at desc, b.id;

-- name: AdminGetBlog :one
select id, title, slug, category_id, summary, content, cover_image_url, cover_image_alt,
       seo_title, meta_description, canonical_url, structured_data, created_at, updated_at, status, published_at,
       coalesce(status = 'published' and published_at > now(), false)::bool as scheduled
  from blog_posts where id = $1;

-- name: AdminCreateBlog :one
-- A new post is a draft (the table's default), on the site once published.
insert into blog_posts (title, slug, category_id, summary, content)
values (sqlc.arg('title'), sqlc.arg('slug'), sqlc.arg('category_id'), sqlc.arg('summary'), sqlc.arg('content'))
returning id;

-- name: AdminPublishBlog :execrows
-- Publishes a post at published_at: on the site at once when that time has
-- passed, or scheduled to go out then.
update blog_posts set status = 'published', published_at = sqlc.arg('published_at'), updated_at = now()
 where id = sqlc.arg('id');

-- name: AdminUnpublishBlog :execrows
-- Takes a post off the site, back to a draft. It keeps its date for when it's
-- published again.
update blog_posts set status = 'draft', updated_at = now() where id = $1;

-- name: AdminGetBlogPages :one
-- A post's address and its categories': the pages that show it.
select b.slug,
       array(select c.slug from blog_categories c
              where c.id = b.category_id
                 or c.id in (select pc.category_id from blog_post_categories pc where pc.post_id = b.id)
              order by c.slug)::text[] as category_slugs
  from blog_posts b
 where b.id = $1;

-- name: AdminGetBlogWords :one
-- A post's words before a save, to tell whether the save changes them, held
-- until the save ends.
select title, summary, content from blog_posts where id = $1 for update;

-- name: AdminUpdateBlog :execrows
-- content_changed moves content_updated_at: the title, summary or what a
-- reader gets from the text changed, not only its markup.
update blog_posts set title = sqlc.arg('title'), slug = sqlc.arg('slug'), category_id = sqlc.arg('category_id'),
       summary = sqlc.arg('summary'), content = sqlc.arg('content'), updated_at = now(),
       content_updated_at = case when sqlc.arg('content_changed')::bool then now() else content_updated_at end
 where id = sqlc.arg('id');

-- name: AdminSetBlogImage :one
-- Returns the previous image so the caller can delete its file.
-- A new picture moves content_updated_at; its alt text alone doesn't.
update blog_posts b set cover_image_url = sqlc.arg('image_url'), cover_image_alt = sqlc.arg('image_alt'), updated_at = now(),
       content_updated_at = case when b.cover_image_url <> sqlc.arg('image_url') then now() else b.content_updated_at end
  from (select cover_image_url as old_url from blog_posts where id = sqlc.arg('id')) prev
 where b.id = sqlc.arg('id')
returning prev.old_url;

-- name: AdminSetBlogImageAlt :execrows
update blog_posts set cover_image_alt = sqlc.arg('image_alt'), updated_at = now() where id = sqlc.arg('id');

-- name: AdminUpdateBlogSEO :execrows
-- The title and description search engines show move content_updated_at.
update blog_posts set seo_title = sqlc.arg('seo_title'), meta_description = sqlc.arg('meta_description'),
       canonical_url = sqlc.arg('canonical_url'), structured_data = sqlc.narg('structured_data'), updated_at = now(),
       content_updated_at = case when seo_title <> sqlc.arg('seo_title') or meta_description <> sqlc.arg('meta_description')
                                 then now() else content_updated_at end
 where id = sqlc.arg('id');

-- name: AdminDeleteBlog :one
delete from blog_posts where id = $1 returning cover_image_url;

-- name: AdminAddMedia :exec
-- A picture uploaded for a post's text, so deleting the post deletes it too.
insert into media (storage_key, content_type, bytes, width, height, alt, post_id, uploaded_by)
values (sqlc.arg('storage_key'), sqlc.arg('content_type'), sqlc.arg('bytes'), sqlc.arg('width'), sqlc.arg('height'),
        sqlc.arg('alt'), sqlc.narg('post_id')::uuid, sqlc.narg('uploaded_by')::uuid);

-- name: AdminDeleteBlogMedia :many
-- A post's pictures, as the post goes: their files are deleted next.
delete from media where post_id = $1 returning storage_key;

-- name: AdminBlogSlugTaken :one
select exists (select 1 from blog_posts
                where slug = sqlc.arg('slug')
                  and (sqlc.narg('exclude_id')::uuid is null or id <> sqlc.narg('exclude_id')::uuid));

-- ---- Staff accounts (create-admin) -------------------------------------------

-- name: AdminPromoteUser :execrows
-- create-admin on an existing account: an owner with the new password, enabled
-- and unlocked.
update users set role = 'owner', password_hash = sqlc.arg('password_hash'), disabled_at = null,
       locked_until = null, failed_logins = 0, updated_at = now()
 where id = sqlc.arg('id');

-- name: AdminCreateOwner :one
insert into users (email, name, role, password_hash)
values (sqlc.arg('email'), sqlc.arg('name'), 'owner', sqlc.arg('password_hash'))
returning id;
