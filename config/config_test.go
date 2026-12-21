package config

import (
	"strings"
	"testing"
)

func env(kv map[string]string) func(string) string {
	return func(k string) string { return kv[k] }
}

// prodEnv is a complete production configuration.
func prodEnv() map[string]string {
	return map[string]string{
		"DATABASE_URL": "postgres://x", "SITE_URL": "https://www.example.test/", "JWT_SECRET": strings.Repeat("s", 32),
		"CONTACT_TO_EMAIL": "office@example.test", "CONTACT_FROM_EMAIL": "website@example.test", "RESEND_API_KEY": "re_x",
		"UPLOADS_DIR": ".", "SITE_DIR": ".",
		"PRIVATE_DIR": "/var/lib/quickwasters/private", "TOTP_KEY": strings.Repeat("ab", 32),
	}
}

func TestLoadDefaults(t *testing.T) {
	cfg, err := load(env(prodEnv()))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Env != "prod" || cfg.ListenAddr != "127.0.0.1:8090" || cfg.SiteURL != "https://www.example.test" || !cfg.PageCache {
		t.Fatalf("defaults = %+v", cfg)
	}
	if cfg.Timezone.String() != "Europe/London" || strings.Join(cfg.TrustedProxies, ",") != "127.0.0.1,::1" {
		t.Fatalf("tz %s proxies %v", cfg.Timezone, cfg.TrustedProxies)
	}
}

// Nothing points anywhere by default: a development run with only the
// required settings sends no email anywhere and has no storage.
func TestNoDefaultsThatPointAnywhere(t *testing.T) {
	cfg, err := load(env(map[string]string{"ENV": "dev", "DATABASE_URL": "x", "SITE_URL": "http://localhost:8080"}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Contact != (ContactConfig{}) || cfg.Mail != (MailConfig{}) || cfg.Storage != (StorageConfig{}) || cfg.Auth != (AuthConfig{}) {
		t.Fatalf("defaults point somewhere: %+v %+v %+v", cfg.Contact, cfg.Mail, cfg.Storage)
	}
	if cfg.PageCache {
		t.Fatal("page cache on in dev")
	}
	if cfg.PostcodesURL != "" {
		t.Fatalf("the borough lookup points at %q", cfg.PostcodesURL)
	}
}

func TestProductionNeedsEverySecret(t *testing.T) {
	for _, key := range []string{"JWT_SECRET", "TOTP_KEY", "CONTACT_TO_EMAIL", "CONTACT_FROM_EMAIL", "RESEND_API_KEY", "UPLOADS_DIR", "SITE_URL", "SITE_DIR", "PRIVATE_DIR"} {
		e := prodEnv()
		delete(e, key)
		if _, err := load(env(e)); err == nil || !strings.Contains(err.Error(), key) {
			t.Errorf("without %s: err = %v", key, err)
		}
	}
}

func TestLoadValidates(t *testing.T) {
	for name, tc := range map[string]struct {
		set  map[string]string
		want string
	}{
		"no database":          {map[string]string{"DATABASE_URL": ""}, "DATABASE_URL is required"},
		"bad env":              {map[string]string{"ENV": "staging"}, "ENV must be dev or prod"},
		"http in prod":         {map[string]string{"SITE_URL": "http://www.example.test"}, "https in production"},
		"relative site":        {map[string]string{"SITE_URL": "www.example.test"}, "absolute http(s) URL"},
		"short jwt secret":     {map[string]string{"JWT_SECRET": "short"}, "at least 32"},
		"short two-step key":   {map[string]string{"TOTP_KEY": "abcd"}, "TOTP_KEY must be 64 hex digits"},
		"two-step key not hex": {map[string]string{"TOTP_KEY": strings.Repeat("zz", 32)}, "TOTP_KEY must be 64 hex digits"},
		"named address":        {map[string]string{"CONTACT_TO_EMAIL": "Office <office@example.test>"}, "plain email address"},
		"half storage":         {map[string]string{"UPLOADS_DIR": "", "GOOGLE_CLOUD_BUCKET": "bucket"}, "go together"},
		"uploads not a folder": {map[string]string{"UPLOADS_DIR": "no-such-folder"}, "UPLOADS_DIR must be a folder"},
		"uploads and a bucket": {map[string]string{"GOOGLE_CLOUD_BUCKET": "bucket", "GOOGLE_APPLICATION_CREDENTIALS": "/etc/x.json"}, "set one, not both"},
		"templates in prod":    {map[string]string{"TEMPLATE_DIR": "web/templates"}, "development only"},
		"no site folder":       {map[string]string{"SITE_DIR": "no-such-folder"}, "SITE_DIR must be"},
		"bad timezone":         {map[string]string{"SITE_TIMEZONE": "Mars/Base"}, "SITE_TIMEZONE"},
		"relative postcodes":   {map[string]string{"POSTCODES_IO_URL": "api.postcodes.io"}, "POSTCODES_IO_URL must be an absolute"},
		"postcodes query":      {map[string]string{"POSTCODES_IO_URL": "https://api.postcodes.io/?key=x"}, "POSTCODES_IO_URL must be an absolute"},
		"postcodes http":       {map[string]string{"POSTCODES_IO_URL": "http://api.postcodes.io"}, "POSTCODES_IO_URL must use https"},
	} {
		t.Run(name, func(t *testing.T) {
			e := prodEnv()
			for k, v := range tc.set {
				e[k] = v
			}
			_, err := load(env(e))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
		})
	}
	if cfg, err := load(env(map[string]string{"DATABASE_URL": "x", "ENV": "dev", "SITE_URL": "http://localhost:8080/"})); err != nil || cfg.SiteURL != "http://localhost:8080" {
		t.Fatalf("dev http site: %v %v", cfg, err)
	}
	// postcodes.io itself, or a copy of it on the server, which may use http.
	for in, want := range map[string]string{
		"https://api.postcodes.io/": "https://api.postcodes.io", "http://127.0.0.1:8000": "http://127.0.0.1:8000", "http://localhost:8000/": "http://localhost:8000",
	} {
		e := prodEnv()
		e["POSTCODES_IO_URL"] = in
		if cfg, err := load(env(e)); err != nil || cfg.PostcodesURL != want {
			t.Errorf("POSTCODES_IO_URL %q: %v %v", in, cfg, err)
		}
	}
}

// Production keeps uploaded images in a folder on the server or in the bucket, and their addresses start with the
// site's /uploads/ or the bucket's.
func TestUploadsFolderOrBucket(t *testing.T) {
	cfg, err := load(env(prodEnv()))
	if err != nil || cfg.Storage.UploadsDir != "." || cfg.ImagePrefix() != "https://www.example.test/uploads/" || cfg.UploadsURL() != "https://www.example.test/uploads" {
		t.Fatalf("folder: %v, %q", err, cfg.ImagePrefix())
	}
	e := prodEnv()
	delete(e, "UPLOADS_DIR")
	e["GOOGLE_CLOUD_BUCKET"], e["GOOGLE_APPLICATION_CREDENTIALS"] = "bucket", "/etc/x.json"
	if cfg, err := load(env(e)); err != nil || cfg.ImagePrefix() != "https://storage.googleapis.com/bucket/" {
		t.Fatalf("bucket: %v, %v", err, cfg)
	}
}

// MAIL_OFF lets production start without an email key, for a test site; only 1 or true (any case) switch it on.
func TestMailOff(t *testing.T) {
	for value, ok := range map[string]bool{"1": true, "true": true, " TRUE ": true, "yes": false, "0": false, "": false} {
		e := prodEnv()
		delete(e, "RESEND_API_KEY")
		e["MAIL_OFF"] = value
		cfg, err := load(env(e))
		if ok != (err == nil) || (ok && !cfg.Mail.Off) {
			t.Errorf("MAIL_OFF=%q without a key: %v", value, err)
		}
	}
	if cfg, err := load(env(prodEnv())); err != nil || cfg.Mail.Off {
		t.Fatalf("by default emails are on: %v", err)
	}
}

// IndexNow is off unless a key is set, as on a test site; the key and the
// address the notices go to are checked.
func TestIndexNow(t *testing.T) {
	cfg, err := load(env(prodEnv()))
	if err != nil || cfg.IndexNowKey != "" || cfg.IndexNowURL != "https://api.indexnow.org/indexnow" {
		t.Fatalf("by default: key %q, to %q, %v", cfg.IndexNowKey, cfg.IndexNowURL, err)
	}
	key := strings.Repeat("a1", 16) // made up, and built so the secret scan doesn't take it for a real one
	for _, c := range []struct {
		key, to string
		ok      bool
	}{
		{key, "", true},
		{"short", "", false},
		{"has_underscore", "", false},
		{key, "http://127.0.0.1:9999/indexnow", true},
		{key, "http://search.example.test/indexnow", false},
		{key, "not a url", false},
	} {
		e := prodEnv()
		e["INDEXNOW_KEY"], e["INDEXNOW_URL"] = c.key, c.to
		cfg, err := load(env(e))
		if c.ok != (err == nil) || (c.ok && cfg.IndexNowKey != c.key) {
			t.Errorf("INDEXNOW_KEY=%q INDEXNOW_URL=%q: %v", c.key, c.to, err)
		}
	}
}
