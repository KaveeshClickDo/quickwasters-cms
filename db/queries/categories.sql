-- name: ListBlogCategories :many
-- The categories the blog pages link to: those with a published post (as its
-- main category or one of its others), with how many, most posts first.
select c.id, c.name, c.slug, c.description, n.posts::int as post_count
  from blog_categories c
  cross join lateral (
        select count(*) as posts
          from blog_posts b
         where b.status = 'published' and b.published_at <= now()
           and (b.category_id = c.id
                or exists (select 1 from blog_post_categories pc
                            where pc.post_id = b.id and pc.category_id = c.id))) n
 where n.posts > 0
 order by n.posts desc, c.name;

-- name: GetBlogCategoryBySlug :one
select id, name, slug, description, seo_title, meta_description
  from blog_categories
 where slug = $1;

-- name: ListBlogCategorySitemapEntries :many
-- The categories with a published post (as its main category or one of its
-- others), each with the newest change among those posts: when one's content
-- changed, or one went out.
select c.slug, max(greatest(b.content_updated_at, b.published_at))::timestamptz as last_mod
  from blog_categories c
  join blog_posts b
    on b.status = 'published' and b.published_at <= now()
   and (b.category_id = c.id
        or exists (select 1 from blog_post_categories pc
                    where pc.post_id = b.id and pc.category_id = c.id))
 group by c.id, c.slug
 order by c.slug;
