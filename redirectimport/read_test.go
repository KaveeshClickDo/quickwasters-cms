package redirectimport

import (
	"reflect"
	"strings"
	"testing"
)

// testMap is shaped like the address map: more columns than the import reads,
// in another order, rows that stay, rules, an address that's gone and kinds of
// address written as patterns.
const testMap = `old_address,kind,page_type,action,new_address,served_by,notes
/,page,home,keep,/,website (page file),
/house-clearance/,page,service,keep,/house-clearance/,website (page file),
/recycling-what-you-know/,post,,keep,/recycling-what-you-know/,cms,
/category/recycling/,category,,keep,/category/recycling/,cms,
/home/,page,,301,/,cms (redirect rule),
/Garden.php,missing,,301,/house-clearance/,cms (redirect rule),page of the old site
/?page_id=155,redirect rule,,301,/,cms (redirect rule),
/author/sam/,wordpress,,410,,cms (address type),
/tag/<slug>/,pattern,,410,,cms (address type),
/x/<slug>/,pattern,,301,/,cms (redirect rule),
`

func TestReadMap(t *testing.T) {
	m, err := ReadMap(strings.NewReader("\uFEFF" + testMap))
	if err != nil {
		t.Fatal(err)
	}
	want := []Redirect{
		{"/home/", "/", notes["page"]},
		{"/Garden.php", "/house-clearance/", notes["missing"]},
		{"/?page_id=155", "/", notes["redirect rule"]},
	}
	if !reflect.DeepEqual(m.Rules, want) {
		t.Errorf("rules:\n got %v\nwant %v", m.Rules, want)
	}
	stays := map[string]bool{"/": true, "/house-clearance/": true, "/recycling-what-you-know/": true, "/category/recycling/": true}
	if !reflect.DeepEqual(m.Stays, stays) {
		t.Errorf("stays = %v, want %v", m.Stays, stays)
	}
}

func TestReadMapRefuses(t *testing.T) {
	for name, tc := range map[string]struct{ csv, want string }{
		"no served_by column": {"old_address,kind,action,new_address\n/a/,page,keep,/a/\n", "no served_by column"},
		"a rule that isn't a 301": {"old_address,kind,action,new_address,served_by\n/a/,page,410,,cms (redirect rule)\n",
			`/a/ is a redirect rule with the action "410"`},
		"no rules":  {"old_address,kind,action,new_address,served_by\n/a/,page,keep,/a/,website (page file)\n", "no redirect rules"},
		"no rows":   {"old_address,kind,action,new_address,served_by\n", "is empty"},
		"not a CSV": {"old_address,kind\n\"/a/,page\n", "the address map"},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := ReadMap(strings.NewReader(tc.csv)); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want one saying %q", err, tc.want)
			}
		})
	}
}

func TestReadIDs(t *testing.T) {
	ids, err := ReadIDs(strings.NewReader("\uFEFFid,type,address,note\n319,post,/recycling-what-you-know/,\n8,page,/home/,\n12,category,/category/recycling/,empty category\n"))
	if err != nil {
		t.Fatal(err)
	}
	want := []ID{{319, "post", "/recycling-what-you-know/"}, {8, "page", "/home/"}, {12, "category", "/category/recycling/"}}
	if !reflect.DeepEqual(ids, want) {
		t.Errorf("got %v, want %v", ids, want)
	}
	for row, wantErr := range map[string]string{
		"x,post,/a/":          `"x" isn't an ID`,
		"0,post,/a/":          `"0" isn't an ID`,
		"5,attachment,/a/":    `5 has the type "attachment"`,
		"5,post,https://a.b/": `5 has the address "https://a.b/"`,
	} {
		if _, err := ReadIDs(strings.NewReader("id,type,address\n" + row + "\n")); err == nil || !strings.Contains(err.Error(), wantErr) {
			t.Errorf("%s: err = %v, want one saying %q", row, err, wantErr)
		}
	}
}
