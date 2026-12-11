// Package redirectimport moves the old site's redirects into the CMS's
// redirects table: the address map's redirect rules, and the addresses
// WordPress answered for an item's ID (/?p=N, /?page_id=N, /?cat=N, and
// /blog/?p=N, the posts' first addresses). Every redirect leads to an address
// that stays on the new site, in one hop.
package redirectimport

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// Redirect is one row for the redirects table.
type Redirect struct {
	From string // a path on this site, with its query if it has one
	To   string // the address that stays, where it now goes
	Note string // where it came from, for the staff who look after the list
}

// Map is what the import takes from the address map.
type Map struct {
	Rules []Redirect      // the rows the CMS serves as redirect rules
	Stays map[string]bool // the addresses that answer as they are on the new site
}

// servedByRule marks the address map's rows that the CMS serves as redirect
// rules. The map's other rows are pages, posts and files that stay, or kinds
// of address that nginx and the CMS handle by rule.
const servedByRule = "cms (redirect rule)"

// notes say where a rule came from, by the address map's kind of address.
var notes = map[string]string{
	"redirect rule": "From the old site: a rule of WordPress's Redirection plugin",
	"page":          "From the old site: an old page address",
	"wordpress":     "From the old site: an address WordPress answered (sitemap or index.php)",
	"old address":   "From the old site: an old address",
	"missing":       "From the old site: a lost address that pages linked to",
}

// ReadMap reads the address map, a CSV file with a header naming the columns
// old_address, kind, action, new_address and served_by (others are ignored).
// Rows that describe a kind of address rather than one ("/category/<slug>/",
// "/…/ written without the final slash") are skipped.
func ReadMap(r io.Reader) (*Map, error) {
	rows, col, err := readCSV(r, "the address map", "old_address", "kind", "action", "new_address", "served_by")
	if err != nil {
		return nil, err
	}
	m := &Map{Stays: map[string]bool{}}
	for _, row := range rows {
		old := row[col["old_address"]]
		if !strings.HasPrefix(old, "/") || strings.ContainsAny(old, " …<>") {
			continue
		}
		action := row[col["action"]]
		switch {
		case action == "keep":
			m.Stays[old] = true
		case row[col["served_by"]] == servedByRule:
			if action != "301" {
				return nil, fmt.Errorf("the address map: %s is a redirect rule with the action %q, not 301", old, action)
			}
			note, ok := notes[row[col["kind"]]]
			if !ok {
				note = "From the old site"
			}
			m.Rules = append(m.Rules, Redirect{From: old, To: row[col["new_address"]], Note: note})
		}
	}
	if len(m.Rules) == 0 {
		return nil, errors.New("the address map has no redirect rules")
	}
	return m, nil
}

// ID is an item's WordPress ID and its address.
type ID struct {
	ID      int
	Type    string // post, page or category
	Address string
}

// ReadIDs reads WordPress's IDs, a CSV file with a header naming the columns
// id, type and address (others are ignored).
func ReadIDs(r io.Reader) ([]ID, error) {
	rows, col, err := readCSV(r, "the ID list", "id", "type", "address")
	if err != nil {
		return nil, err
	}
	var out []ID
	for _, row := range rows {
		n, err := strconv.Atoi(row[col["id"]])
		if err != nil || n <= 0 {
			return nil, fmt.Errorf("the ID list: %q isn't an ID", row[col["id"]])
		}
		id := ID{ID: n, Type: row[col["type"]], Address: row[col["address"]]}
		if _, ok := idForms[id.Type]; !ok {
			return nil, fmt.Errorf("the ID list: %d has the type %q (post, page or category)", n, id.Type)
		}
		if !strings.HasPrefix(id.Address, "/") {
			return nil, fmt.Errorf("the ID list: %d has the address %q", n, id.Address)
		}
		out = append(out, id)
	}
	if len(out) == 0 {
		return nil, errors.New("the ID list is empty")
	}
	return out, nil
}

// readCSV reads a CSV file with a header, and checks the header names the
// columns wanted. It returns the rows after the header, and each column's
// place.
func readCSV(r io.Reader, what string, want ...string) ([][]string, map[string]int, error) {
	rows, err := csv.NewReader(r).ReadAll()
	if err != nil {
		return nil, nil, fmt.Errorf("%s: %w", what, err)
	}
	if len(rows) < 2 {
		return nil, nil, fmt.Errorf("%s is empty", what)
	}
	col := map[string]int{}
	for i, name := range rows[0] {
		col[strings.TrimSpace(strings.TrimPrefix(name, "\uFEFF"))] = i
	}
	for _, name := range want {
		if _, ok := col[name]; !ok {
			return nil, nil, fmt.Errorf("%s has no %s column", what, name)
		}
	}
	return rows[1:], col, nil
}
