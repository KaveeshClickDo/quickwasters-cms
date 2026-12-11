-- name: ListBlogCategories :many
-- The categories the blog pages link to: those with a published post (as its
-- main category or one of its others), by name.
select c.id, c.name, c.slug, c.description
  from blog_categories c
 where exists (select 1 from blog_posts b
                where b.status = 'published' and b.published_at <= now()
                  and (b.category_id = c.id
                       or exists (select 1 from blog_post_categories pc
                                   where pc.post_id = b.id and pc.category_id = c.id)))
 order by c.name;

-- name: GetBlogCategoryBySlug :one
select id, name, slug, description, seo_title, meta_description
  from blog_categories
 where slug = $1;

-- name: ListBlogCategorySitemapEntries :many
-- The categories with a published post (as its main category or one of its
-- others), each with the newest change among those posts.
select c.slug, max(b.updated_at)::timestamptz as last_mod
  from blog_categories c
  join blog_posts b
    on b.status = 'published' and b.published_at <= now()
   and (b.category_id = c.id
        or exists (select 1 from blog_post_categories pc
                    where pc.post_id = b.id and pc.category_id = c.id))
 group by c.id, c.slug
 order by c.slug;
