package redirectimport

import (
	"fmt"
	"strings"
)

// idForms are the addresses WordPress answered for an item's ID: a post's by
// ?p=, under / and under /blog/ (the posts' first addresses); a page's by
// ?page_id=, and by ?p= too (its short link); a category's by ?cat=.
var idForms = map[string][]string{
	"post":     {"/?p=%d", "/blog/?p=%d"},
	"page":     {"/?page_id=%d", "/?p=%d"},
	"category": {"/?cat=%d"},
}

// List puts the map's rules and the addresses of WordPress's IDs together,
// rules first. Every redirect must lead to an address that stays, and none may
// start at one, so each takes one hop: an ID whose item is at an old address
// goes straight to where that address leads now. It returns the list and how
// many of its rows came from the IDs.
func List(m *Map, ids []ID) ([]Redirect, int, error) {
	var out []Redirect
	seen := map[string]string{} // from → to
	add := func(r Redirect) (bool, error) {
		switch {
		case !strings.HasPrefix(r.From, "/") || strings.HasPrefix(r.From, "//") || strings.ContainsAny(r.From, " #"):
			return false, fmt.Errorf("%q isn't a path on this site", r.From)
		case m.Stays[r.From]:
			return false, fmt.Errorf("%s stays on the new site, so it can't redirect", r.From)
		case !m.Stays[r.To]:
			return false, fmt.Errorf("%s leads to %s, which isn't an address that stays", r.From, r.To)
		}
		if to, ok := seen[r.From]; ok {
			if to != r.To {
				return false, fmt.Errorf("%s is listed twice, leading to %s and to %s", r.From, to, r.To)
			}
			return false, nil
		}
		seen[r.From] = r.To
		out = append(out, r)
		return true, nil
	}
	rules := map[string]string{}
	for _, r := range m.Rules {
		rules[r.From] = r.To
		if _, err := add(r); err != nil {
			return nil, 0, fmt.Errorf("the address map: %w", err)
		}
	}
	byID := 0
	for _, id := range ids {
		to := id.Address
		if t, ok := rules[to]; ok {
			to = t
		}
		for _, form := range idForms[id.Type] {
			r := Redirect{From: fmt.Sprintf(form, id.ID), To: to, Note: fmt.Sprintf("From the old site: WordPress's ID of the %s at %s", id.Type, id.Address)}
			added, err := add(r)
			if err != nil {
				return nil, 0, fmt.Errorf("the ID list: %w", err)
			}
			if added {
				byID++
			}
		}
	}
	return out, byID, nil
}
