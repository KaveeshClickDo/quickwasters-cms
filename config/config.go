// Package config reads every environment variable the application uses.
// It is the single source of truth: no other package calls os.Getenv.
//
// No setting has a default that points at a real service or address: email
// addresses, keys and storage are always set by whoever runs the CMS. In
// production the CMS refuses to start without them.
package config

import (
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/mail"
	"net/url"
	"os"
	"strings"
	"time"

	"quickwasters-cms/indexnow"
)

// Config is the whole application configuration.
type Config struct {
	Env         string // "dev" or "prod"
	ListenAddr  string // address the HTTP server binds (behind the website's nginx)
	SiteURL     string // the public site's base URL, no trailing slash
	DatabaseURL string
	// TrustedProxies are the addresses whose X-Forwarded-For is believed (nginx).
	TrustedProxies []string
	// TemplateDir, when set, reads the public page templates from this folder
	// on every request (development), instead of the copies built into the binary.
	TemplateDir string
	// SiteDir is the website's site/ folder, which nginx serves. A post can't
	// take the address of one of its pages: nginx would send the page instead.
	SiteDir string
	// PrivateDir keeps the photos and videos customers send with an enquiry:
	// a folder outside the website's, which only the CMS reads.
	PrivateDir string
	Contact    ContactConfig
	Auth       AuthConfig
	Storage    StorageConfig
	Mail       MailConfig
	Timezone   *time.Location
	// PageCache turns on the in-memory page cache (PAGE_CACHE=on|off). It
	// defaults to on in production and off in dev.
	PageCache bool
	// PostcodesURL is the postcodes.io API (https://api.postcodes.io), asked
	// for the borough of a quote's postcode. Empty: no lookup.
	PostcodesURL string
	// IndexNowKey turns IndexNow on (INDEXNOW_KEY): when a post's pages
	// change, the CMS tells Bing and the other IndexNow search engines, and
	// it serves the key at /{key}.txt to show the site is ours. 8 to 128
	// letters, digits and dashes. Empty: nothing is sent, as on a test site.
	IndexNowKey string
	// IndexNowURL is where the notices go (INDEXNOW_URL): IndexNow's own
	// address, which passes them to every search engine taking part, unless
	// a test points it elsewhere.
	IndexNowURL string
}

// ContactConfig says where enquiry emails go and who they come from.
type ContactConfig struct {
	ToEmail   string
	FromEmail string
}

// AuthConfig holds the key that signs the forms' time stamps (JWT_SECRET, a
// name from the old CMS, where it signed sign-ins too), and the key that
// encrypts the staff's two-step login secrets (TOTP_KEY: 32 bytes as 64 hex
// digits).
type AuthConfig struct {
	JWTSecret string
	TOTPKey   string
}

// TOTPKeyBytes is TOTP_KEY as bytes; nil when it isn't set.
func (a AuthConfig) TOTPKeyBytes() []byte {
	b, err := hex.DecodeString(a.TOTPKey)
	if err != nil || len(b) != 32 {
		return nil
	}
	return b
}

// StorageConfig is where the images uploaded in the admin are kept: a folder on this server (UploadsDir), which the
// CMS serves at /uploads/, or a Google Cloud Storage bucket. Production needs one of the two; development uses
// workspace/uploads when neither is set.
type StorageConfig struct {
	UploadsDir      string
	Bucket          string
	CredentialsFile string
	// ImageVariants turns on srcset for the WebP variants. Leave it off until
	// every stored image has them.
	ImageVariants bool
}

// PublicPrefix is the public URL prefix of objects in the bucket.
func (s StorageConfig) PublicPrefix() string {
	if s.Bucket == "" {
		return ""
	}
	return "https://storage.googleapis.com/" + s.Bucket + "/"
}

// UploadsURL is the address of the uploads folder, when the images are kept on this server.
func (c *Config) UploadsURL() string { return strings.TrimRight(c.SiteURL, "/") + "/uploads" }

// ImagePrefix is the address every uploaded image starts with: the bucket's, or the site's /uploads/.
func (c *Config) ImagePrefix() string {
	if c.Storage.Bucket != "" {
		return c.Storage.PublicPrefix()
	}
	return c.UploadsURL() + "/"
}

// MailConfig is how email goes out: through Resend, or nowhere. Off (MAIL_OFF=1) writes every email to the log
// instead of sending it, in production too: for a test site, so a test quote, invite or reset reaches nobody. On the
// real site it would leave the office without enquiry emails and put customers' details in the log.
type MailConfig struct {
	ResendAPIKey string
	Off          bool
}

// IsDev reports whether the app runs in development mode.
func (c *Config) IsDev() bool { return c.Env == "dev" }

// Load reads the configuration from the environment and validates it.
func Load() (*Config, error) { return load(os.Getenv) }

func load(get func(string) string) (*Config, error) {
	str := func(key, def string) string {
		if v := strings.TrimSpace(get(key)); v != "" {
			return v
		}
		return def
	}
	cfg := &Config{
		Env:            str("ENV", "prod"),
		ListenAddr:     str("LISTEN_ADDR", "127.0.0.1:8090"),
		SiteURL:        strings.TrimRight(str("SITE_URL", ""), "/"),
		DatabaseURL:    str("DATABASE_URL", ""),
		TrustedProxies: list(str("TRUSTED_PROXIES", "127.0.0.1,::1")),
		TemplateDir:    str("TEMPLATE_DIR", ""),
		SiteDir:        str("SITE_DIR", ""),
		PrivateDir:     str("PRIVATE_DIR", ""),
		Contact: ContactConfig{
			ToEmail:   str("CONTACT_TO_EMAIL", ""),
			FromEmail: str("CONTACT_FROM_EMAIL", ""),
		},
		Auth: AuthConfig{JWTSecret: str("JWT_SECRET", ""), TOTPKey: str("TOTP_KEY", "")},
		Storage: StorageConfig{
			UploadsDir:      str("UPLOADS_DIR", ""),
			Bucket:          str("GOOGLE_CLOUD_BUCKET", ""),
			CredentialsFile: str("GOOGLE_APPLICATION_CREDENTIALS", ""),
			ImageVariants:   str("IMAGE_VARIANTS", "") == "true",
		},
		Mail:         MailConfig{ResendAPIKey: str("RESEND_API_KEY", ""), Off: on(str("MAIL_OFF", ""))},
		PostcodesURL: strings.TrimRight(str("POSTCODES_IO_URL", ""), "/"),
		IndexNowKey:  str("INDEXNOW_KEY", ""),
		IndexNowURL:  str("INDEXNOW_URL", indexnow.Endpoint),
	}
	switch str("PAGE_CACHE", "") {
	case "on":
		cfg.PageCache = true
	case "off":
		cfg.PageCache = false
	default:
		cfg.PageCache = cfg.Env != "dev"
	}
	loc, err := time.LoadLocation(str("SITE_TIMEZONE", "Europe/London"))
	if err != nil {
		return nil, fmt.Errorf("SITE_TIMEZONE: %w", err)
	}
	cfg.Timezone = loc
	return cfg, cfg.validate()
}

func (c *Config) validate() error {
	var errs []error
	if c.Env != "dev" && c.Env != "prod" {
		errs = append(errs, fmt.Errorf("ENV must be dev or prod, got %q", c.Env))
	}
	if c.DatabaseURL == "" {
		errs = append(errs, errors.New("DATABASE_URL is required"))
	}
	u, err := url.Parse(c.SiteURL)
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		errs = append(errs, fmt.Errorf("SITE_URL must be an absolute http(s) URL, got %q", c.SiteURL))
	} else if c.Env == "prod" && u.Scheme != "https" {
		errs = append(errs, errors.New("SITE_URL must use https in production"))
	}
	if c.Auth.JWTSecret != "" && len(c.Auth.JWTSecret) < 32 {
		errs = append(errs, errors.New("JWT_SECRET must be at least 32 characters"))
	}
	if c.Auth.TOTPKey != "" && c.Auth.TOTPKeyBytes() == nil {
		errs = append(errs, errors.New("TOTP_KEY must be 64 hex digits (32 random bytes)"))
	}
	for _, e := range []struct{ key, value string }{
		{"CONTACT_TO_EMAIL", c.Contact.ToEmail}, {"CONTACT_FROM_EMAIL", c.Contact.FromEmail},
	} {
		if e.value == "" {
			continue
		}
		if a, err := mail.ParseAddress(e.value); err != nil || a.Address != e.value {
			errs = append(errs, fmt.Errorf("%s must be a plain email address, got %q", e.key, e.value))
		}
	}
	if c.SiteDir != "" {
		if st, err := os.Stat(c.SiteDir); err != nil || !st.IsDir() {
			errs = append(errs, fmt.Errorf("SITE_DIR must be the website's site folder, got %q", c.SiteDir))
		}
	}
	if c.Storage.UploadsDir != "" {
		if st, err := os.Stat(c.Storage.UploadsDir); err != nil || !st.IsDir() {
			errs = append(errs, fmt.Errorf("UPLOADS_DIR must be a folder on this server, got %q", c.Storage.UploadsDir))
		}
		if c.Storage.Bucket != "" {
			errs = append(errs, errors.New("UPLOADS_DIR and GOOGLE_CLOUD_BUCKET: set one, not both"))
		}
	}
	if (c.Storage.Bucket == "") != (c.Storage.CredentialsFile == "") {
		errs = append(errs, errors.New("GOOGLE_CLOUD_BUCKET and GOOGLE_APPLICATION_CREDENTIALS go together"))
	}
	if c.PostcodesURL != "" {
		u, err := url.Parse(c.PostcodesURL)
		switch {
		case err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || u.RawQuery != "" || u.Fragment != "":
			errs = append(errs, fmt.Errorf("POSTCODES_IO_URL must be an absolute http(s) URL, got %q", c.PostcodesURL))
		case c.Env == "prod" && u.Scheme != "https" && !loopback(u.Hostname()):
			// Customers' postcodes never cross the internet unencrypted; a
			// copy of postcodes.io on the server itself may use http.
			errs = append(errs, errors.New("POSTCODES_IO_URL must use https in production, unless it is on this server"))
		}
	}
	if c.IndexNowKey != "" && !indexnow.ValidKey(c.IndexNowKey) {
		errs = append(errs, errors.New("INDEXNOW_KEY must be 8 to 128 letters, digits and dashes"))
	}
	if u, err := url.Parse(c.IndexNowURL); err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		errs = append(errs, fmt.Errorf("INDEXNOW_URL must be an absolute http(s) URL, got %q", c.IndexNowURL))
	} else if c.Env == "prod" && u.Scheme != "https" && !loopback(u.Hostname()) {
		errs = append(errs, errors.New("INDEXNOW_URL must use https in production"))
	}
	if c.Env == "prod" {
		for _, req := range []struct{ key, value string }{
			{"JWT_SECRET", c.Auth.JWTSecret},
			{"TOTP_KEY", c.Auth.TOTPKey},
			{"CONTACT_TO_EMAIL", c.Contact.ToEmail},
			{"CONTACT_FROM_EMAIL", c.Contact.FromEmail},
			{"SITE_DIR", c.SiteDir},
			{"PRIVATE_DIR", c.PrivateDir},
		} {
			if req.value == "" {
				errs = append(errs, fmt.Errorf("%s is required in production", req.key))
			}
		}
		if c.Mail.ResendAPIKey == "" && !c.Mail.Off {
			errs = append(errs, errors.New("RESEND_API_KEY is required in production (or MAIL_OFF=1 on a test site, which sends no email)"))
		}
		if c.Storage.UploadsDir == "" && c.Storage.Bucket == "" {
			errs = append(errs, errors.New("UPLOADS_DIR is required in production (or GOOGLE_CLOUD_BUCKET with GOOGLE_APPLICATION_CREDENTIALS)"))
		}
		if c.TemplateDir != "" {
			errs = append(errs, errors.New("TEMPLATE_DIR is for development only"))
		}
	}
	return errors.Join(errs...)
}

// loopback reports whether host is this machine.
// on reads a switch: 1 or true (any case) is on; anything else, or nothing, is off.
func on(v string) bool {
	v = strings.ToLower(strings.TrimSpace(v))
	return v == "1" || v == "true"
}

func loopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func list(s string) []string {
	var out []string
	for _, v := range strings.Split(s, ",") {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}
