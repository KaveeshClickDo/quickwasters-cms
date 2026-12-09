package admin

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"

	"quickwasters-cms/repository"
	"quickwasters-cms/web/admin/views"
)

// triggerOrder fixes the order htmx fires HX-Trigger events in: close-modal
// last, because closing removes the element the others are dispatched from.
var triggerOrder = []string{"toast", "refresh", "close-modal"}

func trigger(w http.ResponseWriter, events map[string]any) {
	var b strings.Builder
	b.WriteString("{")
	first := true
	write := func(name string, value any) {
		key, _ := json.Marshal(name)
		data, _ := json.Marshal(value)
		if !first {
			b.WriteString(",")
		}
		first = false
		b.Write(key)
		b.WriteString(":")
		b.Write(data)
	}
	for _, name := range triggerOrder {
		if v, ok := events[name]; ok {
			write(name, v)
		}
	}
	for name, v := range events {
		if !slices.Contains(triggerOrder, name) {
			write(name, v)
		}
	}
	b.WriteString("}")
	w.Header().Set("HX-Trigger", b.String())
}

// toast shows a notification after an HTMX request.
func toast(w http.ResponseWriter, kind, message string) {
	trigger(w, map[string]any{"toast": views.Flash{Kind: kind, Message: message}})
}

// saved finishes a modal action: toast, close the modal, refresh the list.
func saved(w http.ResponseWriter, message string) {
	trigger(w, map[string]any{
		"toast":       views.Flash{Kind: "success", Message: message},
		"close-modal": true,
		"refresh":     true,
	})
	w.WriteHeader(http.StatusNoContent)
}

// serviceError reports a failed write as a toast with a matching status.
func (a *Admin) serviceError(w http.ResponseWriter, action string, err error) {
	switch {
	case errors.Is(err, repository.ErrNotFound):
		trigger(w, map[string]any{
			"toast":   views.Flash{Kind: "error", Message: "This record no longer exists. The list has been refreshed."},
			"refresh": true,
		})
		w.WriteHeader(http.StatusNotFound)
	case errors.Is(err, repository.ErrInUse):
		toast(w, "error", "This is still in use. Move or delete what uses it first.")
		w.WriteHeader(http.StatusConflict)
	default:
		if a.Log != nil {
			a.Log.Error("admin: "+action, "err", err)
		}
		toast(w, "error", "Could not "+action+". Please try again.")
		w.WriteHeader(http.StatusInternalServerError)
	}
}

// duplicateField maps a duplicate error to the form field it belongs to.
func duplicateField(err error, errs views.FieldErrors) bool {
	var dup repository.ErrDuplicate
	if !errors.As(err, &dup) {
		return false
	}
	errs[dup.Field] = "Already used by another record. Choose a different value."
	return true
}

// matches reports whether query appears in any of the fields (case-insensitive).
func matches(query string, fields ...string) bool {
	query = strings.ToLower(strings.TrimSpace(query))
	if query == "" {
		return true
	}
	return strings.Contains(strings.ToLower(strings.Join(fields, " ")), query)
}
