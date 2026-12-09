package views

import (
	"net/url"
	"sort"
	"strconv"
	"strings"
)

// Form is the state of an admin form: where it posts, the current values
// (keyed by form field name) and any errors.
type Form struct {
	// Action is the URL the form submits to; Method is "post" or "patch".
	Action string
	Method string
	Values url.Values
	Errors FieldErrors
	// Error is a form-level message shown above the fields.
	Error string
}

// IsEdit reports whether the form updates an existing record.
func (f Form) IsEdit() bool { return f.Method == "patch" }

// Value is the last submitted value of a field.
func (f Form) Value(name string) string {
	all := f.Values[name]
	if len(all) == 0 {
		return ""
	}
	return all[len(all)-1]
}

// Checked reports whether a checkbox field is on.
func (f Form) Checked(name string) bool { return f.Value(name) == "true" }

// Has reports whether a multi-value field contains value.
func (f Form) Has(name, value string) bool {
	for _, v := range f.Values[name] {
		if v == value {
			return true
		}
	}
	return false
}

// Err is the error message for a field.
func (f Form) Err(name string) string { return f.Errors.Get(name) }

// Rows returns the row indexes present under name (name[N][...]).
func (f Form) Rows(name string) []int { return RowIndexes(f.Values, name) }

// NextRow is one past the highest row index, for adding rows.
func (f Form) NextRow(name string) int {
	rows := f.Rows(name)
	if len(rows) == 0 {
		return 0
	}
	return rows[len(rows)-1] + 1
}

// Key builds a nested field name: Key("terminals", 0, "name") = "terminals[0][name]".
func Key(base string, index int, field string) string {
	return base + "[" + strconv.Itoa(index) + "][" + field + "]"
}

// RowIndexes returns the sorted distinct indexes N of keys like key[N][...].
func RowIndexes(values url.Values, key string) []int {
	prefix := key + "["
	seen := map[int]bool{}
	for name := range values {
		rest, ok := strings.CutPrefix(name, prefix)
		if !ok {
			continue
		}
		number, _, ok := strings.Cut(rest, "]")
		if !ok {
			continue
		}
		if index, err := strconv.Atoi(number); err == nil && index >= 0 {
			seen[index] = true
		}
	}
	indexes := make([]int, 0, len(seen))
	for index := range seen {
		indexes = append(indexes, index)
	}
	sort.Ints(indexes)
	return indexes
}
