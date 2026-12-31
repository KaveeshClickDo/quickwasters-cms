//go:build pg

package repository

import (
	"context"
	"fmt"
	"testing"
	"time"
)

// The settings keep where the forms' emails go and who set it, and go back to none: the server's address.
func TestSettings(t *testing.T) {
	r, tx := testRepo(t)
	ctx := context.Background()
	if err := r.AdminSetOfficeEmails(ctx, nil, ""); err != nil {
		t.Fatal(err)
	}
	if s, err := r.AdminSettings(ctx); err != nil || len(s.OfficeEmails) != 0 || s.UpdatedBy != "" {
		t.Fatalf("none set: %+v %v", s, err)
	}
	var staff string
	if err := tx.QueryRow(ctx, "insert into users (email, name, role) values ($1, 'Owen Owner', 'owner') returning id",
		fmt.Sprintf("owen.%d@example.com", time.Now().UnixNano())).Scan(&staff); err != nil {
		t.Fatal(err)
	}
	if err := r.AdminSetOfficeEmails(ctx, []string{"office@example.test", "boss@example.test"}, staff); err != nil {
		t.Fatal(err)
	}
	s, err := r.AdminSettings(ctx)
	if err != nil || fmt.Sprint(s.OfficeEmails) != "[office@example.test boss@example.test]" || s.UpdatedBy != "Owen Owner" || s.UpdatedAt.IsZero() {
		t.Errorf("set: %+v %v", s, err)
	}
	if got, err := r.OfficeEmails(ctx); err != nil || fmt.Sprint(got) != "[office@example.test boss@example.test]" {
		t.Errorf("OfficeEmails: %v %v", got, err)
	}
	if err := r.AdminSetOfficeEmails(ctx, nil, staff); err != nil {
		t.Fatal(err)
	}
	if got, err := r.OfficeEmails(ctx); err != nil || len(got) != 0 {
		t.Errorf("back to none: %v %v", got, err)
	}

	// The AI switches: both on unless turned off.
	if err := r.AdminSetAISwitches(ctx, true, true, ""); err != nil {
		t.Fatal(err)
	}
	if search, training, err := r.AISwitches(ctx); err != nil || !search || !training {
		t.Errorf("both on: %v %v %v", search, training, err)
	}
	if err := r.AdminSetAISwitches(ctx, true, false, staff); err != nil {
		t.Fatal(err)
	}
	if search, training, err := r.AISwitches(ctx); err != nil || !search || training {
		t.Errorf("training off: %v %v %v", search, training, err)
	}
	if s, err := r.AdminSettings(ctx); err != nil || !s.AISearch || s.AITraining || s.UpdatedBy != "Owen Owner" {
		t.Errorf("settings: %+v %v", s, err)
	}
}

// The availability bar keeps its words and end, and who set them, shows only before the end, and comes down with
// neither.
func TestAvailability(t *testing.T) {
	r, tx := testRepo(t)
	ctx := context.Background()
	var staff string
	if err := tx.QueryRow(ctx, "insert into users (email, name, role) values ($1, 'Olive Office', 'office') returning id",
		fmt.Sprintf("olive.%d@example.com", time.Now().UnixNano())).Scan(&staff); err != nil {
		t.Fatal(err)
	}
	if err := r.AdminSetAvailability(ctx, Availability{}, ""); err != nil {
		t.Fatal(err)
	}
	if a, err := r.Availability(ctx); err != nil || a.Text != "" || a.Until != nil || a.ShowsAt(time.Now()) {
		t.Fatalf("none: %+v %v", a, err)
	}
	until := time.Date(2030, 1, 2, 16, 0, 0, 0, time.UTC)
	if err := r.AdminSetAvailability(ctx, Availability{Text: "Next slot: today 2pm to 4pm", Until: &until}, staff); err != nil {
		t.Fatal(err)
	}
	a, err := r.Availability(ctx)
	if err != nil || a.Text != "Next slot: today 2pm to 4pm" || a.Until == nil || !a.Until.Equal(until) {
		t.Fatalf("set: %+v %v", a, err)
	}
	if !a.ShowsAt(until.Add(-time.Minute)) || a.ShowsAt(until) || a.ShowsAt(until.Add(time.Minute)) {
		t.Error("it shows only before its end")
	}
	if s, err := r.AdminSettings(ctx); err != nil || s.UpdatedBy != "Olive Office" {
		t.Errorf("who changed the settings: %+v %v", s, err)
	}
	if (Availability{Text: "No end"}).ShowsAt(time.Now()) || (Availability{Until: &until}).ShowsAt(until.Add(-time.Hour)) {
		t.Error("a bar needs both its words and its end")
	}
}
