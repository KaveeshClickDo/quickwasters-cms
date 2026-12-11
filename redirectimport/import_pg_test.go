//go:build pg

package redirectimport

import (
	"context"
	"os"
	"testing"

	"github.com/jackc/pgx/v5"

	"quickwasters-cms/db"
)

// testTx is a transaction on the test database, rolled back when the test
// ends, with the redirects table emptied inside it. Import takes it as its
// Beginner and writes in a savepoint.
func testTx(t *testing.T) pgx.Tx {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	pool, err := db.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if _, err := db.Migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback(ctx) })
	if _, err := tx.Exec(ctx, "delete from redirects"); err != nil {
		t.Fatal(err)
	}
	return tx
}

func TestImport(t *testing.T) {
	ctx := context.Background()
	tx := testTx(t)
	list := []Redirect{
		{"/home/", "/", "From the old site: an old page address"},
		{"/?p=319", "/recycling-what-you-know/", "From the old site: WordPress's ID of the post at /recycling-what-you-know/"},
	}
	s, err := Import(ctx, tx, list)
	if err != nil {
		t.Fatal(err)
	}
	if s != (Summary{Added: 2}) {
		t.Errorf("first run: %+v, want 2 added", s)
	}

	// Staff switch one off, it has been used, and a rule of their own is added.
	for _, sql := range []string{
		"update redirects set enabled = false, hits = 5 where from_path = '/home/'",
		"insert into redirects (from_path, to_url, status) values ('/staff-made/', '', 410)",
	} {
		if _, err := tx.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	list[1].To = "/zero-waste-swaps-to-create-less-waste/"
	s, err = Import(ctx, tx, list)
	if err != nil {
		t.Fatal(err)
	}
	if s != (Summary{Updated: 1, Unchanged: 1}) {
		t.Errorf("second run: %+v, want 1 updated and 1 unchanged", s)
	}

	rows, err := tx.Query(ctx, "select from_path, to_url, status, enabled, hits, note from redirects order by from_path collate \"C\"")
	if err != nil {
		t.Fatal(err)
	}
	type row struct {
		from, to string
		status   int16
		enabled  bool
		hits     int64
		note     string
	}
	got, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (row, error) {
		var x row
		err := r.Scan(&x.from, &x.to, &x.status, &x.enabled, &x.hits, &x.note)
		return x, err
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []row{
		{"/?p=319", "/zero-waste-swaps-to-create-less-waste/", 301, true, 0, list[1].Note},
		{"/home/", "/", 301, false, 5, list[0].Note},
		{"/staff-made/", "", 410, true, 0, ""},
	}
	if len(got) != len(want) {
		t.Fatalf("rows:\n got %+v\nwant %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("row %d:\n got %+v\nwant %+v", i, got[i], want[i])
		}
	}
}

func TestImportWritesNothingOnError(t *testing.T) {
	ctx := context.Background()
	tx := testTx(t)
	// The second row breaks the table's rule that an address starts with "/".
	if _, err := Import(ctx, tx, []Redirect{{"/home/", "/", ""}, {"home", "/", ""}}); err == nil {
		t.Fatal("no error for an address without its /")
	}
	var n int
	if err := tx.QueryRow(ctx, "select count(*) from redirects").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Errorf("%d rows written, want none", n)
	}
}
