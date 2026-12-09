// Command querylist regenerates db/sqlc/queries_gen.go. Run it after
// `go tool sqlc generate` (go generate ./db/... does both).
package main

import (
	"flag"
	"log"

	"quickwasters-cms/internal/querylist"
)

func main() {
	dir := flag.String("dir", "db/sqlc", "sqlc output directory")
	flag.Parse()
	if err := querylist.Write(*dir); err != nil {
		log.Fatal(err)
	}
}
