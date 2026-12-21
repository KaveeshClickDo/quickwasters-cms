//go:build pg

package repository

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// TestBlogPostPages: a post's pages are its own and every category's that lists
// it, its main one and its others, with the blog's list.
func TestBlogPostPages(t *testing.T) {
	ctx := context.Background()
	p, tx := testRepo(t)
	furniture := addCategory(t, p, "Furniture", "furniture")
	beds := addCategory(t, p, "Beds", "beds")
	id := addPost(t, p, tx, "old-beds", furniture, time.Now().Add(-time.Hour))
	pages, err := p.AdminBlogPages(ctx, id)
	if err != nil || strings.Join(pages.Paths(), " ") != "/old-beds/ /blog/ /category/furniture/" {
		t.Fatalf("pages %+v, %v", pages, err)
	}
	if _, err := tx.Exec(ctx, "insert into blog_post_categories (post_id, category_id) values ($1, $2)", id, beds); err != nil {
		t.Fatal(err)
	}
	if pages, err = p.AdminBlogPages(ctx, id); err != nil || strings.Join(pages.Paths(), " ") != "/old-beds/ /blog/ /category/beds/ /category/furniture/" {
		t.Fatalf("with another category: %+v, %v", pages, err)
	}
	for _, missing := range []string{"00000000-0000-4000-8000-000000000000", "nope"} {
		if _, err := p.AdminBlogPages(ctx, missing); !errors.Is(err, ErrNotFound) {
			t.Errorf("pages of %q: %v", missing, err)
		}
	}
}
