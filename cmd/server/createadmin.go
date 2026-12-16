package server

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net/mail"
	"os"
	"strings"

	"golang.org/x/term"

	"quickwasters-cms/auth"
	"quickwasters-cms/config"
	"quickwasters-cms/db"
	"quickwasters-cms/repository"
)

// CreateAdmin is `go run . create-admin`: it asks for an email, a name and a
// password (never taken as an argument, so it stays out of shell history) and
// creates an owner account, or makes the account with that email an owner
// with the new password, enabled and unlocked, and two-step login to set up
// again. It's how the first owner gets in, and the way back for one who has
// lost their phone and their recovery codes.
func CreateAdmin(ctx context.Context) error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("configuration: %w", err)
	}
	in := bufio.NewReader(os.Stdin)
	ask := func(prompt string) (string, error) {
		fmt.Fprint(os.Stderr, prompt)
		s, err := in.ReadString('\n')
		return strings.TrimSpace(s), err
	}
	email, err := ask("Email: ")
	if err != nil {
		return err
	}
	if a, err := mail.ParseAddress(email); err != nil || a.Address != email {
		return errors.New("not a valid email address")
	}
	name, err := ask("Name (optional): ")
	if err != nil {
		return err
	}
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		return errors.New("run this in a terminal: the password is read without echo")
	}
	fmt.Fprint(os.Stderr, "Password (12+ characters): ")
	pw, err := term.ReadPassword(int(os.Stdin.Fd()))
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return err
	}
	fmt.Fprint(os.Stderr, "Repeat password: ")
	again, err := term.ReadPassword(int(os.Stdin.Fd()))
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return err
	}
	if string(pw) != string(again) {
		return errors.New("passwords do not match")
	}
	if problem := auth.PasswordProblem(string(pw)); problem != "" {
		return errors.New(problem)
	}
	hash, err := auth.HashPassword(string(pw))
	if err != nil {
		return err
	}
	pool, err := db.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	repo := repository.NewPostgres(pool)
	id, created, err := repo.MakeAdmin(ctx, name, email, hash, true)
	if err != nil {
		return err
	}
	entry := repository.AuditEntry{Action: "user.owner", SubjectType: "user", SubjectID: id,
		Summary: "Made " + email + " an owner with a new password and two-step login to set up again, from the server's command line"}
	if created {
		entry.Action, entry.Summary = "user.create", "Created the owner account "+email+", from the server's command line"
		fmt.Fprintln(os.Stderr, "Created owner account", email)
	} else {
		fmt.Fprintln(os.Stderr, "Existing account", email, "is now an owner with the new password")
	}
	if err := repo.AdminRecordAudit(ctx, entry); err != nil {
		fmt.Fprintln(os.Stderr, "The change log couldn't record it:", err)
	}
	return nil
}
