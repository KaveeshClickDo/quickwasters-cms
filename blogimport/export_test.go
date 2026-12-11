package blogimport

import (
	"strings"
	"testing"
)

func TestReadAddresses(t *testing.T) {
	const good = "\uFEFFold_address,kind,action,new_address,notes\n" +
		"/,home,keep,/,\n" +
		"/home/,page,301,/,\n" +
		"/author/sam/,author,410,,\n" +
		"/…/ written without the final slash,rule,301,the same address with the slash,\n" +
		"/category/<slug>/page/N/,rule,keep,,\n" +
		"\"/?p=N, /?page_id=N\",rule,301,the page,\n"
	m, err := ReadAddresses(strings.NewReader(good))
	if err != nil {
		t.Fatal(err)
	}
	if len(m) != 3 || m["/home/"].New != "/" || m["/author/sam/"].Action != "410" {
		t.Fatalf("got %v", m)
	}
	for _, tc := range []struct{ name, csv, want string }{
		{"no action column", "old_address,new_address\n/,/\n", "no action column"},
		{"unknown action", "old_address,action,new_address\n/x/,302,/y/\n", `action "302"`},
		{"redirect without a target", "old_address,action,new_address\n/x/,301,\n", "no new address"},
	} {
		if _, err := ReadAddresses(strings.NewReader(tc.csv)); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v", tc.name, err)
		}
	}
}

func TestLookup(t *testing.T) {
	for path, want := range map[string]string{
		"/old/":         "/new/",
		"/old":          "/new/",
		"/OLD/":         "/new/",
		"/Old":          "/new/",
		"/?page_id=159": "/man-and-van-rubbish-removal/",
		"/nowhere/":     "",
		"/?page_id=1":   "",
	} {
		a, ok := testMap.Lookup(path)
		if ok != (want != "") || a.New != want {
			t.Errorf("Lookup(%q) = %v %v, want %q", path, a, ok, want)
		}
	}
}

func TestReadExport(t *testing.T) {
	const ok = `{"categories":[{"slug":"tips","name":"Tips"},{"slug":"news","name":"News"}],
		"posts":[{"wp_id":1,"slug":"a","url":"https://www.quickwasters.co.uk/a/","import":true,"title":"A",
			"published_at":"2024-08-05T09:37:47Z","main_category":"news","categories":["tips","news"]},
			{"wp_id":2,"slug":"b","import":false}]}`
	e, err := ReadExport(strings.NewReader(ok))
	if err != nil || len(e.Posts) != 2 || e.Posts[0].MainCategory != "news" {
		t.Fatalf("got %+v, %v", e, err)
	}
	for _, tc := range []struct{ name, json, want string }{
		{"unknown category", `{"categories":[{"slug":"tips","name":"Tips"}],"posts":[{"wp_id":1,"slug":"a","import":true,"title":"A","published_at":"2024-01-01T00:00:00Z","main_category":"tips","categories":["tips","news"]}]}`, "doesn't list"},
		{"main category not one of its own", `{"categories":[{"slug":"tips","name":"Tips"},{"slug":"news","name":"News"}],"posts":[{"wp_id":1,"slug":"a","import":true,"title":"A","published_at":"2024-01-01T00:00:00Z","main_category":"news","categories":["tips"]}]}`, "isn't one of its categories"},
		{"no date", `{"categories":[{"slug":"tips","name":"Tips"}],"posts":[{"wp_id":1,"slug":"a","import":true,"title":"A","main_category":"tips","categories":["tips"]}]}`, "no date"},
		{"same address twice", `{"categories":[],"posts":[{"wp_id":1,"slug":"a"},{"wp_id":2,"slug":"a"}]}`, "another post has"},
		{"category twice", `{"categories":[{"slug":"tips","name":"Tips"},{"slug":"tips","name":"More tips"}],"posts":[]}`, "twice"},
		{"no posts", `{"categories":[],"posts":[]}`, "no posts"},
	} {
		if _, err := ReadExport(strings.NewReader(tc.json)); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v", tc.name, err)
		}
	}
}
