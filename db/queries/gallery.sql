-- The gallery's before-and-after photos of jobs: gallery_items, with each
-- photo kept as media (no post). Crew upload them as drafts; the office or the
-- owner checks each one and publishes it.

-- name: AdminAddGalleryPhoto :one
-- One of a job's photos, before an item names it.
insert into media (storage_key, content_type, bytes, width, height, uploaded_by)
values (sqlc.arg('storage_key'), sqlc.arg('content_type'), sqlc.arg('bytes'), sqlc.arg('width'), sqlc.arg('height'),
        sqlc.narg('uploaded_by')::uuid)
returning id;

-- name: AdminAddGalleryItem :one
-- A job's photos, as a draft.
insert into gallery_items (title, area, before_media_id, after_media_id, uploaded_by)
values (sqlc.arg('title'), sqlc.arg('area'), sqlc.narg('before_media_id')::uuid, sqlc.arg('after_media_id')::uuid,
        sqlc.narg('uploaded_by')::uuid)
returning id;

-- name: AdminGalleryItems :many
-- One page of the items, newest first: every item, or one status's, or one
-- person's uploads.
select g.id, g.title, g.area, g.status, g.published_at, g.created_at,
       coalesce(g.uploaded_by::text, '')::text as uploaded_by, coalesce(u.name, '')::text as uploader,
       a.storage_key as after_key, a.width as after_width, a.height as after_height,
       coalesce(b.storage_key, '')::text as before_key, coalesce(b.width, 0)::int as before_width,
       coalesce(b.height, 0)::int as before_height
  from gallery_items g
  join media a on a.id = g.after_media_id
  left join media b on b.id = g.before_media_id
  left join users u on u.id = g.uploaded_by
 where (sqlc.narg('status')::text is null or g.status = sqlc.narg('status')::text)
   and (sqlc.narg('uploaded_by')::uuid is null or g.uploaded_by = sqlc.narg('uploaded_by')::uuid)
 order by g.created_at desc, g.id
 limit sqlc.arg('lim')::int offset sqlc.arg('off')::int;

-- name: AdminCountGalleryItems :one
select count(*)::int
  from gallery_items g
 where (sqlc.narg('status')::text is null or g.status = sqlc.narg('status')::text)
   and (sqlc.narg('uploaded_by')::uuid is null or g.uploaded_by = sqlc.narg('uploaded_by')::uuid);

-- name: AdminGalleryItem :one
select g.id, g.title, g.area, g.status, g.published_at, g.created_at,
       coalesce(g.uploaded_by::text, '')::text as uploaded_by, coalesce(u.name, '')::text as uploader,
       a.storage_key as after_key, a.width as after_width, a.height as after_height,
       coalesce(b.storage_key, '')::text as before_key, coalesce(b.width, 0)::int as before_width,
       coalesce(b.height, 0)::int as before_height
  from gallery_items g
  join media a on a.id = g.after_media_id
  left join media b on b.id = g.before_media_id
  left join users u on u.id = g.uploaded_by
 where g.id = sqlc.arg('id')::uuid;

-- name: AdminUpdateGalleryItem :execrows
update gallery_items
   set title = sqlc.arg('title'), area = sqlc.arg('area'), updated_at = now()
 where id = sqlc.arg('id')::uuid;

-- name: AdminPublishGalleryItem :execrows
-- A draft goes on the gallery page.
update gallery_items
   set status = 'published', published_at = now(), updated_at = now()
 where id = sqlc.arg('id')::uuid and status = 'draft';

-- name: AdminDeleteGalleryItem :one
-- An item as it goes, with its photos, which go next.
delete from gallery_items
 where id = sqlc.arg('id')::uuid
returning after_media_id, before_media_id;

-- name: AdminDeleteGalleryPhotos :many
delete from media
 where id = any(sqlc.arg('ids')::uuid[])
returning storage_key;

-- name: AdminCountGalleryDrafts :one
-- The photos waiting to be checked.
select count(*)::int from gallery_items where status = 'draft';

-- ---- The gallery page ---------------------------------------------------------

-- name: GalleryJobs :many
-- One page of the gallery page: the published jobs, newest first.
select g.id, g.title, g.area, g.published_at,
       a.storage_key as after_key, a.width as after_width, a.height as after_height,
       coalesce(b.storage_key, '')::text as before_key, coalesce(b.width, 0)::int as before_width,
       coalesce(b.height, 0)::int as before_height
  from gallery_items g
  join media a on a.id = g.after_media_id
  left join media b on b.id = g.before_media_id
 where g.status = 'published'
 order by g.published_at desc, g.id
 limit sqlc.arg('lim')::int offset sqlc.arg('off')::int;

-- name: GalleryJobsCount :one
-- How many jobs the gallery page has, and when the latest of them last changed
-- (the epoch when it has none).
select count(*)::int as total, coalesce(max(updated_at), 'epoch'::timestamptz)::timestamptz as changed
  from gallery_items
 where status = 'published';
