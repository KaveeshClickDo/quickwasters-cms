package redirectimport

import (
	"reflect"
	"strings"
	"testing"
)

func readTestMap(t *testing.T) *Map {
	t.Helper()
	m, err := ReadMap(strings.NewReader(testMap))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestList(t *testing.T) {
	m := readTestMap(t)
	ids := []ID{
		{319, "post", "/recycling-what-you-know/"},
		{8, "page", "/home/"}, // an old address: its IDs go straight to where it leads
		{12, "category", "/category/recycling/"},
		{155, "page", "/"}, // /?page_id=155 is a rule already, with the same target: listed once
	}
	list, byID, err := List(m, ids)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, r := range list {
		got = append(got, r.From+" → "+r.To)
	}
	want := []string{
		"/home/ → /", "/Garden.php → /house-clearance/", "/?page_id=155 → /",
		"/?p=319 → /recycling-what-you-know/", "/blog/?p=319 → /recycling-what-you-know/",
		"/?page_id=8 → /", "/?p=8 → /",
		"/?cat=12 → /category/recycling/",
		"/?p=155 → /",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got\n  %s\nwant\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
	if byID != 6 {
		t.Errorf("%d rows from the IDs, want 6", byID)
	}
	if n := list[5].Note; n != "From the old site: WordPress's ID of the page at /home/" {
		t.Errorf("note = %q", n)
	}
}

// Anything that would take more than one hop, or lead nowhere, stops the list.
func TestListRefuses(t *testing.T) {
	for name, tc := range map[string]struct {
		rule *Redirect
		id   *ID
		want string
	}{
		"a rule to an address that doesn't stay": {rule: &Redirect{From: "/a/", To: "/gone/"}, want: "/a/ leads to /gone/, which isn't an address that stays"},
		"a rule to another rule":                 {rule: &Redirect{From: "/a/", To: "/home/"}, want: "/a/ leads to /home/"},
		"a rule from an address that stays":      {rule: &Redirect{From: "/house-clearance/", To: "/"}, want: "/house-clearance/ stays on the new site"},
		"a rule from another site":               {rule: &Redirect{From: "//example.com/", To: "/"}, want: `"//example.com/" isn't a path on this site`},
		"the same address to two places":         {rule: &Redirect{From: "/home/", To: "/house-clearance/"}, want: "/home/ is listed twice, leading to / and to /house-clearance/"},
		"an ID at an address that doesn't stay":  {id: &ID{5, "post", "/gone/"}, want: "the ID list: /?p=5 leads to /gone/"},
		"an ID that a rule sends elsewhere":      {id: &ID{155, "page", "/house-clearance/"}, want: "the ID list: /?page_id=155 is listed twice"},
	} {
		t.Run(name, func(t *testing.T) {
			m := readTestMap(t)
			var ids []ID
			if tc.rule != nil {
				m.Rules = append(m.Rules, *tc.rule)
			}
			if tc.id != nil {
				ids = append(ids, *tc.id)
			}
			if _, _, err := List(m, ids); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want one saying %q", err, tc.want)
			}
		})
	}
}
