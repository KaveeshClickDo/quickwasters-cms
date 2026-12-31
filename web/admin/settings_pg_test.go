//go:build pg

package admin

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"
)

type fakeTestMail struct {
	to    []string
	by    string
	err   error
	calls int
}

func (f *fakeTestMail) SendTest(_ context.Context, to []string, by string) error {
	f.calls++
	f.to, f.by = to, by
	return f.err
}

// The owner sets where the forms' emails go: checked addresses, up to 5, without repeats, kept and written in the
// change log; the page says where they go when none is set; and a test email goes to them, or says why it couldn't.
func TestSettingsPage(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	e.adm.OfficeDefault = "server@example.test"
	tm := &fakeTestMail{}
	e.adm.TestMail = tm
	e.exec("update settings set enquiry_to = '{}', ai_search_crawlers = true, ai_training_crawlers = true, updated_by = null")
	// The changes made in one transaction share a time, so each is looked for by its words.
	logged := func(summary string) bool {
		var n int
		if err := e.tx.QueryRow(ctx, "select count(*) from audit_log where action like 'setting.%' and summary = $1", summary).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n == 1
	}

	expect(t, "the page", e.get("/admin/settings"), 200, "<h1", "Settings", "The office's email", "the server&#39;s address, server@example.test",
		"Send a test email")
	expect(t, "a wrong address", e.do("POST", "/admin/settings/office-emails", url.Values{"office_emails": {"office@example.test\nnot an address"}}), 422,
		"isn&#39;t an email address.", "not an address")
	six := "a1@example.test\na2@example.test\na3@example.test\na4@example.test\na5@example.test\na6@example.test"
	expect(t, "too many", e.do("POST", "/admin/settings/office-emails", url.Values{"office_emails": {six}}), 422, "Up to 5 addresses.")
	if s, _ := e.store.AdminSettings(ctx); len(s.OfficeEmails) != 0 {
		t.Fatalf("kept with errors: %v", s.OfficeEmails)
	}

	w := e.do("POST", "/admin/settings/office-emails", url.Values{"office_emails": {" Office@example.test , boss@example.test\r\noffice@example.test "}})
	if w.Code != 204 || w.Header().Get("HX-Redirect") != "/admin/settings" {
		t.Fatalf("saved: %d to %q", w.Code, w.Header().Get("HX-Redirect"))
	}
	if f := flashOf(t, w); f.Kind != "success" || f.Message != "Saved: the forms' emails go to Office@example.test, boss@example.test." {
		t.Errorf("flash %+v", f)
	}
	if s, _ := e.store.AdminSettings(ctx); strings.Join(s.OfficeEmails, " ") != "Office@example.test boss@example.test" || s.UpdatedBy != "Ada" {
		t.Errorf("kept %+v", s)
	}
	if !logged("Had the forms' emails sent to Office@example.test, boss@example.test") {
		t.Errorf("not in the change log: %q", "Had the forms' emails sent to Office@example.test, boss@example.test")
	}
	expect(t, "shown", e.get("/admin/settings"), 200, "Office@example.test\nboss@example.test", "Last changed by Ada")

	// A test email: to the saved addresses, by who asked, and in the change log.
	w = e.do("POST", "/admin/settings/test-email", nil)
	if f := flashOf(t, w); tm.calls != 1 || strings.Join(tm.to, " ") != "Office@example.test boss@example.test" || tm.by != "Ada" || f.Kind != "success" {
		t.Errorf("test: %+v, flash %+v", tm, f)
	}
	if !logged("Sent a test email to Office@example.test, boss@example.test") {
		t.Errorf("not in the change log: %q", "Sent a test email to Office@example.test, boss@example.test")
	}
	tm.err = errors.New("the email service said no")
	if f := flashOf(t, e.do("POST", "/admin/settings/test-email", nil)); f.Kind != "error" || !strings.Contains(f.Message, "the email service said no") {
		t.Errorf("failed test: %+v", f)
	}
	e.adm.EmailOff = true
	if f := flashOf(t, e.do("POST", "/admin/settings/test-email", nil)); tm.calls != 2 || f.Kind != "info" {
		t.Errorf("emails off: %d calls, %+v", tm.calls, f)
	}
	e.adm.EmailOff = false

	// Back to none: the server's address, which the test goes to then.
	e.do("POST", "/admin/settings/office-emails", url.Values{"office_emails": {"  "}})
	if !logged("Had the forms' emails sent to the server's address, server@example.test") {
		t.Errorf("not in the change log: %q", "Had the forms' emails sent to the server's address, server@example.test")
	}
	tm.err = nil
	e.do("POST", "/admin/settings/test-email", nil)
	if strings.Join(tm.to, " ") != "server@example.test" {
		t.Errorf("test with none set: %v", tm.to)
	}

	// The AI switches: both on at first; an unticked box turns its kind off, and the change log says which.
	expect(t, "the switches", e.get("/admin/settings"), 200, "AI search and AI training", `name="ai_search" checked`, `name="ai_training" checked`)
	if f := flashOf(t, e.do("POST", "/admin/settings/ai", url.Values{"ai_search": {"on"}})); f.Kind != "success" {
		t.Errorf("saved: %+v", f)
	}
	if s, _ := e.store.AdminSettings(ctx); !s.AISearch || s.AITraining {
		t.Errorf("kept: search %v, training %v", s.AISearch, s.AITraining)
	}
	if !logged("Turned AI training off") || logged("Turned AI search on") {
		t.Error("the change log doesn't say training went off, alone")
	}
	expect(t, "shown", e.get("/admin/settings"), 200, `name="ai_search" checked`)
	if strings.Contains(e.get("/admin/settings").Body.String(), `name="ai_training" checked`) {
		t.Error("training still shown on")
	}
	e.do("POST", "/admin/settings/ai", url.Values{"ai_search": {"on"}, "ai_training": {"on"}})
	if !logged("Turned AI training on") {
		t.Error("training back on isn't in the change log")
	}
}
