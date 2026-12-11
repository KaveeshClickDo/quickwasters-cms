// Command quickwasters-cms serves the Quick Wasters CMS: the admin, the blog
// pages and the form endpoints, behind the website's nginx.
//
//	quickwasters-cms                  run the server
//	quickwasters-cms migrate          bring the database up to date
//	quickwasters-cms migrate status   list the migrations and which are applied
//	quickwasters-cms create-admin     create an owner account, or make an account an owner (asks for the password)
//	quickwasters-cms import-blog -links <map.csv> [-dry-run] <export.json>
//	                                  move the WordPress blog in (package blogimport)
//	quickwasters-cms import-redirects -ids <ids.csv> [-dry-run] <map.csv>
//	                                  move the old site's redirects in (package redirectimport)
package main

import (
	"context"
	"fmt"
	"os"
	_ "time/tzdata" // London time without the system's time zone files

	"quickwasters-cms/cmd/server"
)

func main() {
	run := server.Run
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "create-admin":
			run = server.CreateAdmin
		case "migrate":
			run = func(ctx context.Context) error { return server.Migrate(ctx, os.Args[2:]) }
		case "import-blog":
			run = func(ctx context.Context) error { return server.ImportBlog(ctx, os.Args[2:]) }
		case "import-redirects":
			run = func(ctx context.Context) error { return server.ImportRedirects(ctx, os.Args[2:]) }
		default:
			fmt.Fprintln(os.Stderr, "quickwasters-cms: unknown command", os.Args[1])
			os.Exit(2)
		}
	}
	if err := run(context.Background()); err != nil {
		fmt.Fprintln(os.Stderr, "quickwasters-cms:", err)
		os.Exit(1)
	}
}
