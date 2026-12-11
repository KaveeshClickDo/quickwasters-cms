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
