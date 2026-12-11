package blogimport

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strings"
)

// Addresses is the address map: for each old address on the live site, what
// the new site does with it. Links in the posts follow it.
type Addresses map[string]Address

// Address is one row of the map. Action is "keep" (the address stays),
// "301" or "fix" (links go to New instead), or "404" or "410" (the address
// is gone, so links to it are removed and their text kept).
type Address struct {
	Action string
	New    string
}

// ReadAddresses reads the map, a CSV file with a header naming the columns
// old_address, action and new_address (others are ignored). Rows that
// describe a kind of address rather than one ("/…/ written without the final
// slash", "/category/<slug>/page/N/") are skipped: Lookup applies the
// slash and capital letter rules itself.
func ReadAddresses(r io.Reader) (Addresses, error) {
	rows, err := csv.NewReader(r).ReadAll()
	if err != nil {
		return nil, fmt.Errorf("the address map: %w", err)
	}
	if len(rows) < 2 {
		return nil, errors.New("the address map is empty")
	}
	col := map[string]int{}
	for i, name := range rows[0] {
		col[strings.TrimSpace(strings.TrimPrefix(name, "\uFEFF"))] = i
	}
	for _, name := range []string{"old_address", "action", "new_address"} {
		if _, ok := col[name]; !ok {
			return nil, fmt.Errorf("the address map has no %s column", name)
		}
	}
	m := Addresses{}
	for _, row := range rows[1:] {
		old := row[col["old_address"]]
		if !strings.HasPrefix(old, "/") || strings.ContainsAny(old, " …<>") {
			continue
		}
		a := Address{Action: row[col["action"]], New: row[col["new_address"]]}
		switch a.Action {
		case "keep", "301", "fix":
			if !strings.HasPrefix(a.New, "/") {
				return nil, fmt.Errorf("the address map: %s has the action %s but no new address", old, a.Action)
			}
		case "404", "410":
		default:
			return nil, fmt.Errorf("the address map: %s has the action %q", old, a.Action)
		}
		m[old] = a
	}
	return m, nil
}

// Lookup finds an address (a path, with its query if it has one) as the new
// site will: as written, in lower case, and with the final slash added.
func (m Addresses) Lookup(path string) (Address, bool) {
	p, q, _ := strings.Cut(path, "?")
	tries := []string{p, strings.ToLower(p)}
	if !strings.HasSuffix(p, "/") {
		tries = append(tries, p+"/", strings.ToLower(p)+"/")
	}
	for _, t := range tries {
		if q != "" {
			t += "?" + q
		}
		if a, ok := m[t]; ok {
			return a, true
		}
	}
	return Address{}, false
}
