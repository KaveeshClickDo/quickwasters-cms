// Command dev runs the CMS for development with one command, from the
// quickwasters-cms folder:
//
//	go run ./tools/dev              start PostgreSQL and the CMS
//	go run ./tools/dev -reset       start again with a new, empty database
//	go run ./tools/dev -no-sample   leave an empty blog empty
//
// It starts PostgreSQL in Docker (compose.yaml), brings the database up to
// date, adds the made-up sample blog (db/devdata) when the blog is empty,
// makes the development owner login, and runs the CMS on this PC with
// development settings. It changes no database but the one in compose.yaml.
//
// As on the server, visitors reach the CMS through the website's nginx
// (quickwasters-website: docker compose up, http://localhost:8080), which adds
// the shared header and footer to the CMS's pages. SITE_URL is that address.
package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"quickwasters-cms/auth"
	"quickwasters-cms/cmd/server"
	"quickwasters-cms/config"
	"quickwasters-cms/db"
	"quickwasters-cms/db/devdata"
	"quickwasters-cms/repository"
)

const (
	// databaseURL is the database in compose.yaml.
	databaseURL = "postgres://qw:qw-dev@127.0.0.1:5432/qw?sslmode=disable"

	// The development owner login. It is made only in the development
	// database, and set again at every start, so it always works.
	ownerEmail    = "owner@example.test"
	ownerPassword = "dev-owner-password"
	ownerName     = "Dev Owner"

	// sessionKeyFile keeps JWT_SECRET between runs, so a restart doesn't
	// refuse a form opened before it. workspace/ is ignored by git.
	sessionKeyFile = "workspace/dev-session-key"
	// totpKeyFile keeps TOTP_KEY between runs, so two-step login set up once
	// keeps working.
	totpKeyFile = "workspace/dev-totp-key"
	uploadsDir  = "workspace/uploads"
)

func main() {
	reset := flag.Bool("reset", false, "delete the development database and uploaded images, and start with new ones")
	noSample := flag.Bool("no-sample", false, "don't add the sample blog to an empty blog")
	flag.Parse()
	if flag.NArg() > 0 {
		flag.Usage()
		os.Exit(2)
	}
	if err := run(context.Background(), *reset, !*noSample); err != nil {
		fmt.Fprintln(os.Stderr, "dev:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, reset, sample bool) error {
	if !inRepoFolder() {
		return errors.New("run this from the quickwasters-cms folder: go run ./tools/dev")
	}
	if _, err := exec.LookPath("docker"); err != nil {
		return errors.New("needs Docker: install Docker Desktop, start it, and run this again")
	}
	if reset {
		if err := compose("down", "--volumes"); err != nil {
			return fmt.Errorf("%w (is Docker running?)", err)
		}
		if err := os.RemoveAll(uploadsDir); err != nil {
			return err
		}
		say("deleted the development database and the uploaded images")
	}
	if err := compose("up", "--detach", "--wait", "db"); err != nil {
		return fmt.Errorf("%w (is Docker running, and port 5432 free?)", err)
	}
	if err := prepare(ctx, sample); err != nil {
		return err
	}
	key, err := sessionKey(sessionKeyFile)
	if err != nil {
		return fmt.Errorf("session key: %w", err)
	}
	totpKey, err := sessionKey(totpKeyFile)
	if err != nil {
		return fmt.Errorf("two-step key: %w", err)
	}
	for _, name := range setEnv(key, totpKey) {
		say("ignoring %s: in development, emails go to the log and images to %s", name, uploadsDir)
	}
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("configuration: %w", err)
	}
	fmt.Fprintf(os.Stderr, `
  Blog:   %[1]s/blog/   through the website's nginx, with the header and footer
          (start it in quickwasters-website: docker compose up)
  Admin:  %[2]s/admin   (sign in with %[3]s and %[4]s)
  The CMS on its own: %[2]s/blog/   (no header and footer)
  Stop with Ctrl+C. PostgreSQL keeps running in Docker until: docker compose stop

`, cfg.SiteURL, cmsURL(cfg.ListenAddr), ownerEmail, ownerPassword)
	return server.Run(ctx)
}

// cmsURL is the CMS's own address, from the address it listens on.
func cmsURL(listen string) string {
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		return "http://" + listen
	}
	switch host {
	case "", "0.0.0.0", "::", "127.0.0.1", "::1":
		host = "localhost"
	}
	return "http://" + net.JoinHostPort(host, port)
}

// inRepoFolder reports whether the working folder is the repo's: the CMS
// finds its templates and uploads, and docker compose its file, from there.
func inRepoFolder() bool {
	mod, err := os.ReadFile("go.mod")
	if err != nil {
		return false
	}
	first, _, _ := strings.Cut(string(mod), "\n")
	_, statErr := os.Stat("compose.yaml")
	return strings.TrimSpace(first) == "module quickwasters-cms" && statErr == nil
}

// compose runs docker compose on compose.yaml, showing its output.
func compose(args ...string) error {
	cmd := exec.Command("docker", append([]string{"compose", "--file", "compose.yaml"}, args...)...)
	cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("docker compose %s: %w", strings.Join(args, " "), err)
	}
	return nil
}

// prepare checks that the database is the development one, brings it up to
// date, adds the sample blog to an empty blog, and sets the owner login.
func prepare(ctx context.Context, sample bool) error {
	pool, err := db.Connect(ctx, databaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := devdata.CheckDatabase(ctx, pool); err != nil {
		return err
	}
	applied, err := db.Migrate(ctx, pool)
	for _, v := range applied {
		say("applied migration %05d", v)
	}
	if err != nil {
		return err
	}
	if sample {
		added, err := devdata.Seed(ctx, pool, time.Now())
		if err != nil {
			return fmt.Errorf("sample blog: %w", err)
		}
		if added {
			say("added the sample blog: %d made-up categories and %d posts", len(devdata.Categories), len(devdata.Posts))
		}
	}
	hash, err := auth.HashPassword(ownerPassword)
	if err != nil {
		return err
	}
	// Two-step login stays as it was set up, so a restart doesn't ask for it again.
	if _, _, err := repository.NewPostgres(pool).MakeAdmin(ctx, ownerName, ownerEmail, hash, false); err != nil {
		return fmt.Errorf("owner login: %w", err)
	}
	return nil
}

// sessionKey reads the development session key from file, or makes one and
// keeps it there.
func sessionKey(file string) (string, error) {
	if b, err := os.ReadFile(file); err == nil {
		if key := strings.TrimSpace(string(b)); len(key) >= 32 {
			return key, nil
		}
	}
	b := make([]byte, 32)
	_, _ = rand.Read(b) // never fails
	key := hex.EncodeToString(b)
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return "", err
	}
	return key, os.WriteFile(file, []byte(key+"\n"), 0o600)
}

// websiteSite is the website's site/ folder when the two repositories are
// side by side.
const websiteSite = "../quickwasters-website/site"

// localOnly are the settings that reach real services. They are removed, so
// nothing done in development emails anyone or writes to the image bucket.
// POSTCODES_IO_URL only reads (a quote's borough), so it stays when it's set:
// POSTCODES_IO_URL=https://api.postcodes.io go run ./tools/dev
var localOnly = []string{"RESEND_API_KEY", "GOOGLE_CLOUD_BUCKET", "GOOGLE_APPLICATION_CREDENTIALS"}

// setEnv sets the development settings for the CMS. ENV and DATABASE_URL are
// always these; the others only when not set already, so one can be changed
// for a run (PAGE_CACHE=on go run ./tools/dev). It returns the names of the
// localOnly settings it removed.
func setEnv(sessionKey, totpKey string) (removed []string) {
	_ = os.Setenv("ENV", "dev")
	_ = os.Setenv("DATABASE_URL", databaseURL)
	for _, kv := range [][2]string{
		// The website's nginx in front of the CMS: canonical addresses, the
		// sitemap and uploaded images point there, as they will on the server.
		{"SITE_URL", "http://localhost:8080"},
		{"TEMPLATE_DIR", "web/templates"}, // template changes show on reload
		{"JWT_SECRET", sessionKey},
		{"TOTP_KEY", totpKey},
		// Made up, so the forms can be sent: in development, emails are
		// written to the log, never sent (RESEND_API_KEY is dropped below).
		{"CONTACT_TO_EMAIL", "office@example.test"},
		{"CONTACT_FROM_EMAIL", "website@example.test"},
	} {
		if strings.TrimSpace(os.Getenv(kv[0])) == "" {
			_ = os.Setenv(kv[0], kv[1])
		}
	}
	// The website next to this folder, when it is there: a post can't take
	// the address of one of its pages.
	if os.Getenv("SITE_DIR") == "" {
		if st, err := os.Stat(websiteSite); err == nil && st.IsDir() {
			_ = os.Setenv("SITE_DIR", websiteSite)
		}
	}
	for _, name := range localOnly {
		if os.Getenv(name) != "" {
			removed = append(removed, name)
		}
		_ = os.Unsetenv(name)
	}
	return removed
}

func say(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "dev: "+format+"\n", args...)
}
