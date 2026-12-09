-- name: ListBlogCategories :many
select id, name, slug, description
  from blog_categories
 order by name;

-- name: GetBlogCategoryBySlug :one
select id, name, slug, description
  from blog_categories
 where slug = $1;

-- name: ListBlogCategorySitemapEntries :many
select slug, updated_at
  from blog_categories
 order by created_at, id;
