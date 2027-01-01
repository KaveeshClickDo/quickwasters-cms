-- name: HitRedirect :one
-- The switched-on rule for an old address, counted as a hit. A rule written
-- exactly as the address wins over one that differs only in case; among
-- those, the oldest.
update redirects
   set hits = hits + 1, last_hit_at = now()
 where id = (select r.id
               from redirects r
              where r.enabled and lower(r.from_path) = lower(sqlc.arg(from_path)::text)
              order by r.from_path = sqlc.arg(from_path)::text desc, r.created_at, r.id
              limit 1)
returning to_url, status;

-- ---- The admin's redirects screen ---------------------------------------------

-- name: AdminListRedirects :many
-- One page of the rules, the most used first: every rule, or those whose
-- addresses or note hold q, and one state's (on, off, gone).
select id, from_path, to_url, status, enabled, hits, last_hit_at, note, updated_at
  from redirects
 where (sqlc.narg('q')::text is null
        or strpos(lower(from_path), lower(sqlc.narg('q')::text)) > 0
        or strpos(lower(to_url), lower(sqlc.narg('q')::text)) > 0
        or strpos(lower(note), lower(sqlc.narg('q')::text)) > 0)
   and (sqlc.narg('state')::text is null
        or (sqlc.narg('state')::text = 'on' and enabled and status <> 410)
        or (sqlc.narg('state')::text = 'gone' and enabled and status = 410)
        or (sqlc.narg('state')::text = 'off' and not enabled))
 order by hits desc, lower(from_path), id
 limit sqlc.arg('lim')::int offset sqlc.arg('off')::int;

-- name: AdminCountRedirects :one
select count(*)::int
  from redirects
 where (sqlc.narg('q')::text is null
        or strpos(lower(from_path), lower(sqlc.narg('q')::text)) > 0
        or strpos(lower(to_url), lower(sqlc.narg('q')::text)) > 0
        or strpos(lower(note), lower(sqlc.narg('q')::text)) > 0)
   and (sqlc.narg('state')::text is null
        or (sqlc.narg('state')::text = 'on' and enabled and status <> 410)
        or (sqlc.narg('state')::text = 'gone' and enabled and status = 410)
        or (sqlc.narg('state')::text = 'off' and not enabled));

-- name: AdminGetRedirect :one
select id, from_path, to_url, status, enabled, hits, last_hit_at, note, updated_at
  from redirects where id = $1;

-- name: AdminCreateRedirect :one
insert into redirects (from_path, to_url, status, enabled, note)
values (sqlc.arg('from_path'), sqlc.arg('to_url'), sqlc.arg('status'), sqlc.arg('enabled'), sqlc.arg('note'))
returning id;

-- name: AdminUpdateRedirect :execrows
-- A rule changed keeps its hits.
update redirects
   set from_path = sqlc.arg('from_path'), to_url = sqlc.arg('to_url'), status = sqlc.arg('status'),
       enabled = sqlc.arg('enabled'), note = sqlc.arg('note'), updated_at = now()
 where id = sqlc.arg('id');

-- name: AdminDeleteRedirect :execrows
delete from redirects where id = $1;

-- name: AdminRedirectClash :one
-- What a rule's addresses are to the other rules: another rule that starts at
-- its start in any case, whether its target is where another rule starts
-- (two hops), and whether another rule leads to its start (two hops the other
-- way). except is the rule itself, when it's being changed.
select coalesce((select r.from_path from redirects r
                  where lower(r.from_path) = lower(sqlc.arg('from_path')::text) and r.id::text <> sqlc.arg('except')::text
                  limit 1), '')::text as same_start,
       exists(select 1 from redirects r
               where lower(r.from_path) = lower(sqlc.arg('to_url')::text) and r.id::text <> sqlc.arg('except')::text)::bool as target_starts_one,
       exists(select 1 from redirects r
               where r.status <> 410 and lower(r.to_url) = lower(sqlc.arg('from_path')::text) and r.id::text <> sqlc.arg('except')::text)::bool as start_is_a_target;

-- name: AdminPostOrCategoryAt :one
-- Whether a blog post or a category lives at an address, so no rule may start there.
select (exists(select 1 from blog_posts where '/' || slug || '/' = lower(sqlc.arg('path')::text))
        or exists(select 1 from blog_categories where '/category/' || slug || '/' = lower(sqlc.arg('path')::text)))::bool;

-- ---- A post moving to a new address -------------------------------------------

-- name: AdminDeleteRedirectsFrom :exec
-- The rules starting at a post's two addresses, in any case, as it moves: the
-- new one is the post's now, and the old one gets a rule of its own.
delete from redirects where lower(from_path) in (lower(sqlc.arg('old_path')::text), lower(sqlc.arg('new_path')::text));

-- name: AdminRepointRedirects :exec
-- The rules that led to a post's old address lead to its new one, so each
-- stays one hop.
update redirects set to_url = sqlc.arg('new_path')::text, updated_at = now()
 where to_url = sqlc.arg('old_path')::text;

-- name: AdminAddPostRedirect :one
-- The rule that sends a post's old address on to its new one.
insert into redirects (from_path, to_url, status, note)
values (sqlc.arg('old_path')::text, sqlc.arg('new_path')::text, 301, sqlc.arg('note')::text)
returning id;
