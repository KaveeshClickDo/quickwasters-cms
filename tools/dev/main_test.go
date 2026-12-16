package main

import (
	"os"
	"path/filepath"
	"testing"

	"quickwasters-cms/config"
)

func TestSessionKeyIsKept(t *testing.T) {
	file := filepath.Join(t.TempDir(), "workspace", "dev-session-key")
	first, err := sessionKey(file)
	if err != nil || len(first) != 64 {
		t.Fatalf("new key %q (%v)", first, err)
	}
	if again, err := sessionKey(file); err != nil || again != first {
		t.Fatalf("second run made a new key %q (%v)", again, err)
	}
	if err := os.WriteFile(file, []byte("too short\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if replaced, err := sessionKey(file); err != nil || len(replaced) != 64 || replaced == first {
		t.Fatalf("a short key wasn't replaced: %q (%v)", replaced, err)
	}
}

// The development settings make a valid configuration, keep what is set
// already, never use another database, and never reach real services.
func TestSetEnv(t *testing.T) {
	for _, name := range []string{"ENV", "DATABASE_URL", "SITE_URL", "TEMPLATE_DIR", "JWT_SECRET", "PAGE_CACHE",
		"LISTEN_ADDR", "CONTACT_TO_EMAIL", "CONTACT_FROM_EMAIL", "TRUSTED_PROXIES", "SITE_TIMEZONE", "IMAGE_VARIANTS", "SITE_DIR"} {
		t.Setenv(name, "")
	}
	t.Setenv("ENV", "prod")
	t.Setenv("DATABASE_URL", "postgres://someone@db.example.test/qw")
	t.Setenv("PAGE_CACHE", "on")
	t.Setenv("RESEND_API_KEY", "re_x")
	t.Setenv("GOOGLE_CLOUD_BUCKET", "bucket")
	t.Setenv("GOOGLE_APPLICATION_CREDENTIALS", "key.json")

	removed := setEnv("k0123456789abcdef0123456789abcdef", "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef")
	if len(removed) != 3 {
		t.Errorf("removed %v, want the three settings that reach real services", removed)
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	// SITE_URL is the website's nginx, which sits in front of the CMS.
	if !cfg.IsDev() || cfg.DatabaseURL != databaseURL || cfg.SiteURL != "http://localhost:8080" || cfg.TemplateDir != "web/templates" ||
		cfg.Auth.JWTSecret != "k0123456789abcdef0123456789abcdef" || len(cfg.Auth.TOTPKeyBytes()) != 32 || !cfg.PageCache ||
		cfg.Contact.ToEmail != "office@example.test" || cfg.Contact.FromEmail != "website@example.test" ||
		cfg.Mail.ResendAPIKey != "" || cfg.Storage.Bucket != "" || cfg.Storage.CredentialsFile != "" || cfg.SiteDir != "" {
		t.Fatalf("settings: %+v", cfg)
	}

	// With the website next to this folder, its pages guard the post addresses.
	root := t.TempDir()
	for _, dir := range []string{"quickwasters-cms", "quickwasters-website/site"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(filepath.Join(root, "quickwasters-cms"))
	setEnv("k0123456789abcdef0123456789abcdef", "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef")
	if cfg, err := config.Load(); err != nil || cfg.SiteDir != websiteSite {
		t.Fatalf("SITE_DIR next to the website: %+v %v", cfg, err)
	}
}

func TestCMSURL(t *testing.T) {
	for listen, want := range map[string]string{
		"127.0.0.1:8090": "http://localhost:8090", // the default
		":8090":          "http://localhost:8090",
		"[::1]:8090":     "http://localhost:8090",
		"10.0.0.5:9000":  "http://10.0.0.5:9000",
		"[fd00::5]:9000": "http://[fd00::5]:9000",
	} {
		if got := cmsURL(listen); got != want {
			t.Errorf("cmsURL(%q) = %q, want %q", listen, got, want)
		}
	}
}

func TestInRepoFolder(t *testing.T) {
	t.Chdir("../..")
	if !inRepoFolder() {
		t.Error("the repo folder isn't recognised")
	}
	t.Chdir(t.TempDir())
	if inRepoFolder() {
		t.Error("an empty folder is taken for the repo")
	}
}
