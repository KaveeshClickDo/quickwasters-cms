// Package server wires configuration, database, templates and routes into an
// http.Server, and runs it until SIGINT/SIGTERM.
package server

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"quickwasters-cms/auth"
	"quickwasters-cms/cache"
	"quickwasters-cms/config"
	"quickwasters-cms/db"
	"quickwasters-cms/db/sqlc"
	"quickwasters-cms/httpx"
	"quickwasters-cms/indexnow"
	"quickwasters-cms/mail"
	"quickwasters-cms/postcodes"
	"quickwasters-cms/repository"
	"quickwasters-cms/services"
	"quickwasters-cms/storage"
	"quickwasters-cms/web"
	"quickwasters-cms/web/admin"
)

// Pinger is the part of the database the health check needs.
type Pinger interface {
	Ping(context.Context) error
}

// Deps are everything the HTTP handler needs; tests pass fakes.
type Deps struct {
	Config     *config.Config
	Views      *web.Views
	DB         Pinger
	Content    repository.Content
	Enquiries  repository.Enquiries
	Accounts   repository.Accounts
	AdminStore admin.Store
	Cache      *cache.Cache // nil: no page cache
	Log        *slog.Logger
	Secret     []byte             // signs the forms' time stamps (JWT_SECRET)
	TOTPKey    []byte             // seals the staff's two-step secrets (TOTP_KEY); nil: a random one (tests)
	Mail       mail.Sender        // enquiry emails
	Store      storage.Store      // nil: image uploads unavailable
	Private    storage.Private    // customers' photos and videos
	Boroughs   web.BoroughFinder  // a quote's borough from its postcode; nil: no lookup
	IndexNow   *indexnow.Notifier // tells search engines of changed pages; nil: off
	Now        func() time.Time
}

// cachedPaths is the page cache's allow-list: public pages that are the same
// for every visitor. Only 200 responses are stored, so an unknown address
// never fills the cache.
func cachedPaths(path string) bool {
	if path == "/sitemap-blog.xml" || path == "/blog/" || strings.HasPrefix(path, "/blog/page/") || strings.HasPrefix(path, "/category/") ||
		strings.HasPrefix(path, "/gallery/page/") {
		return true
	}
	// A post: "/post-name/".
	s := strings.TrimSuffix(strings.TrimPrefix(path, "/"), "/")
	return strings.HasSuffix(path, "/") && s != "" && !strings.Contains(s, "/") && s != "admin" && s != "api"
}

// Templates loads the public page templates with the application's functions.
func Templates(cfg *config.Config, log *slog.Logger) (*web.Views, error) {
	images := web.ImageVariants{Enabled: cfg.Storage.ImageVariants, Prefix: cfg.ImagePrefix(), SiteDir: cfg.SiteDir}
	return web.NewViews(cfg.TemplateDir, web.Funcs(cfg.Timezone, images), log)
}

// enquiryEmails keeps the emails about enquiries in the database, for each
// enquiry's history.
type enquiryEmails struct{ store repository.Enquiries }

func (l enquiryEmails) LogEnquiryEmail(ctx context.Context, e services.SentEmail) error {
	return l.store.LogEnquiryEmail(ctx, repository.EnquiryEmailIn{Number: e.Number, Kind: e.Kind, To: e.To, ReplyTo: e.ReplyTo,
		Subject: e.Subject, Text: e.Text, HTML: e.HTML, Status: e.Status, Error: e.Error, SentBy: e.SentBy, NextAttempt: e.NextAttempt})
}

// officeEmails reads where the forms' emails go (repository.Postgres).
type officeEmails interface {
	OfficeEmails(ctx context.Context) ([]string, error)
}

// outboxStore gives the email sender (services.Outbox) the database's outbox.
type outboxStore struct{ repo repository.Outbox }

func (s outboxStore) DueEmails(ctx context.Context, limit int) ([]services.OutboxEmail, error) {
	rs, err := s.repo.DueEmails(ctx, limit)
	out := make([]services.OutboxEmail, 0, len(rs))
	for _, r := range rs {
		out = append(out, services.OutboxEmail{ID: r.ID, Kind: r.Kind, To: r.To, ReplyTo: r.ReplyTo, Subject: r.Subject, HTML: r.HTML, Tries: r.Tries})
	}
	return out, err
}

func (s outboxStore) EmailSent(ctx context.Context, id string) error {
	return s.repo.EmailSent(ctx, id)
}

func (s outboxStore) EmailNotSent(ctx context.Context, id, reason string, next time.Time, giveUp bool) error {
	return s.repo.EmailNotSent(ctx, id, reason, next, giveUp)
}

func (s outboxStore) EmailSkipped(ctx context.Context, id string) error {
	return s.repo.EmailSkipped(ctx, id)
}

// NewHandler builds the router with its middleware.
func NewHandler(d Deps) http.Handler {
	mux := http.NewServeMux()
	cfg := d.Config
	clientIP := httpx.ClientIP(cfg.TrustedProxies)
	secure := !cfg.IsDev()
	// Staff sign-ins, kept in the database; only the admin's addresses get the cookie.
	sessions := &auth.Sessions{Store: d.Accounts, Secure: secure, ClientIP: clientIP, Now: d.Now, Log: d.Log}
	// Enquiries' emails: the forms' to the office and the customer, and the
	// prices the office sends from the inbox.
	enquiryMail := &services.Enquiries{Mail: d.Mail, To: cfg.Contact.ToEmail, From: cfg.Contact.FromEmail, TZ: cfg.Timezone, Log: d.Log, Now: d.Now}
	if d.Enquiries != nil {
		enquiryMail.Emails = enquiryEmails{d.Enquiries}
	}
	// Where the forms' emails go, as the owner set it in the admin's Settings.
	if o, ok := d.Enquiries.(officeEmails); ok {
		enquiryMail.Office = func(ctx context.Context) []string {
			a, err := o.OfficeEmails(ctx)
			if err != nil && d.Log != nil {
				d.Log.Error("the office's addresses couldn't be read: the server's is used", "err", err)
			}
			return a
		}
	}
	h := &web.Handlers{
		Config: cfg, Views: d.Views, Content: d.Content, Log: d.Log,
		Images: web.ImageVariants{Enabled: cfg.Storage.ImageVariants, Prefix: cfg.ImagePrefix(), SiteDir: cfg.SiteDir},
		Secret: d.Secret, ClientIP: clientIP,
		Enquiries:    enquiryMail,
		EnquiryStore: d.Enquiries, Private: d.Private, Boroughs: d.Boroughs,
		FormLimit: httpx.NewLimiter(5, 10*time.Minute),
		Now:       d.Now,
	}
	if c, ok := d.Content.(web.CrawlerSettings); ok {
		h.Crawlers = c
	}
	if b, ok := d.Content.(web.AvailabilitySettings); ok {
		h.Availability = b
	}
	if g, ok := d.Content.(web.GallerySource); ok {
		h.GalleryJobs = g
	}
	var uploader *services.ImageUploader
	if d.Store != nil {
		uploader = &services.ImageUploader{Store: d.Store, MaxFiles: 5, MaxBytes: 5 << 20}
	}
	serverError := http.HandlerFunc(h.ServerError)

	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		w.Header().Set("Cache-Control", "no-store")
		if err := d.DB.Ping(ctx); err != nil {
			d.Log.Error("health check: database", "err", err)
			httpx.JSON(w, http.StatusServiceUnavailable, map[string]string{"status": "database unavailable"})
			return
		}
		httpx.JSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})

	// The blog, at the current site's addresses; posts ("/post-name/") are
	// answered by the fallback below.
	mux.HandleFunc("GET /blog/{$}", h.Blogs)
	mux.HandleFunc("GET /blog/page/{n}/{$}", h.Blogs)
	mux.HandleFunc("GET /category/{slug}/{$}", h.BlogCategory)
	mux.HandleFunc("GET /category/{slug}/page/{n}/{$}", h.BlogCategory)
	mux.HandleFunc("GET /gallery/{$}", h.Gallery)
	mux.HandleFunc("GET /gallery/page/{n}/{$}", h.Gallery)
	// The same addresses without their final slash go to the fallback, which
	// adds the slash (301) only when the page is there. Left to the router,
	// they would get a 307 to a page that may not be there.
	for _, pattern := range []string{"GET /blog", "GET /blog/page/{n}", "GET /category/{slug}", "GET /category/{slug}/page/{n}", "GET /gallery", "GET /gallery/page/{n}"} {
		mux.HandleFunc(pattern, h.Fallback)
	}
	// The blog's sitemap; the website's /sitemap.xml lists it next to its own.
	mux.HandleFunc("GET /sitemap-blog.xml", h.BlogSitemap)
	mux.HandleFunc("GET /robots.txt", h.Robots)
	mux.HandleFunc("GET /parts/availability.html", h.AvailabilityPart)
	if key := cfg.IndexNowKey; key != "" {
		// The IndexNow key, at the site's root, shows the search engines the
		// notices come from the site. nginx sends a .txt it hasn't got here.
		mux.HandleFunc("GET /"+key+".txt", func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			_, _ = w.Write([]byte(key))
		})
	}

	// Forms on the website's pages post here (contact, quote, data-request),
	// with the time stamp nginx writes into them.
	mux.HandleFunc("GET /api/forms/stamp", h.FormStamp)
	mux.HandleFunc("POST /api/forms/{form}", h.FormSubmit)

	if dir, ok := d.Store.(storage.Dir); ok {
		// Images uploaded in the admin, kept on this server (UPLOADS_DIR, or development's folder).
		mux.Handle("GET /uploads/", http.StripPrefix("/uploads/", dir.Handler()))
	}

	// With email off (development, or MAIL_OFF on a test site) nothing is sent (mail.Log), so the owner is shown an
	// invite's link instead.
	_, emailOff := d.Mail.(mail.Log)
	totpKey := d.TOTPKey
	if len(totpKey) != 32 {
		totpKey = make([]byte, 32)
		_, _ = rand.Read(totpKey)
	}
	twoStepBox, err := auth.NewSecretBox(totpKey)
	if err != nil {
		panic(err) // a 32-byte key always makes one
	}
	adm := &admin.Admin{Store: d.AdminStore, Uploader: uploader, Files: d.Store, Cache: purger{d.Cache}, Prices: enquiryMail, Private: d.Private, Log: d.Log, Secure: secure, Preview: h.BlogPreview,
		SiteDir: cfg.SiteDir, Sessions: sessions, Accounts: d.Accounts, LoginLimit: httpx.NewLimiter(10, 15*time.Minute), ClientIP: clientIP,
		StaffMail: &services.StaffMail{Mail: d.Mail, From: cfg.Contact.FromEmail, SiteURL: cfg.SiteURL, TZ: cfg.Timezone}, EmailOff: emailOff, Now: d.Now,
		ResetLimit: httpx.NewLimiter(5, time.Hour), TwoStepBox: twoStepBox, OfficeDefault: cfg.Contact.ToEmail, TestMail: enquiryMail}
	if d.IndexNow != nil {
		adm.IndexNow = d.IndexNow
	}
	adminHandler := adm.Handler()
	mux.Handle("/admin", adminHandler)
	mux.Handle("/admin/", adminHandler)

	// Everything else: a post, or the 404 page. Registered last and least
	// specific, so it never shadows a route.
	mux.HandleFunc("/", h.Fallback)

	// CSRF: Go's cross-origin protection rejects state-changing requests a
	// browser sends from another site (Sec-Fetch-Site / Origin), so forms need
	// no tokens and cached pages stay the same for everyone.
	csrf := http.NewCrossOriginProtection()
	return httpx.Chain(mux,
		httpx.Logger(d.Log, clientIP, admin.LinkPaths...),
		httpx.Recover(d.Log, serverError, admin.LinkPaths...),
		securityHeaders,
		csrf.Handler,
		d.Cache.Middleware(cachedPaths),
	)
}

// purger adapts an optional *cache.Cache to admin.Purger.
type purger struct{ c *cache.Cache }

func (p purger) Purge() { p.c.Purge() }

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		h.Set("X-Frame-Options", "SAMEORIGIN")
		next.ServeHTTP(w, r)
	})
}

// Run starts the server and blocks until it is stopped by a signal.
func Run(ctx context.Context) error {
	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("configuration: %w", err)
	}
	var handler slog.Handler = slog.NewJSONHandler(os.Stdout, nil)
	if cfg.IsDev() {
		handler = slog.NewTextHandler(os.Stdout, nil)
	}
	log := slog.New(handler)

	// Load the templates before touching the database: a broken template fails fast.
	views, err := Templates(cfg, log)
	if err != nil {
		return fmt.Errorf("templates: %w", err)
	}
	pool, err := db.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	if n, err := db.Pending(ctx, pool); err != nil {
		return fmt.Errorf("checking the database migrations: %w", err)
	} else if n > 0 {
		return fmt.Errorf("the database is missing %d migration(s): run `quickwasters-cms migrate` first", n)
	}
	if err := db.CheckQueries(ctx, pool, sqlc.AllQueries); err != nil {
		return err
	}
	var pageCache *cache.Cache
	if cfg.PageCache {
		pageCache = cache.New(2000, 64<<20)
	}
	secret := []byte(cfg.Auth.JWTSecret)
	if len(secret) == 0 { // dev only: config requires JWT_SECRET in production
		secret = make([]byte, 32)
		_, _ = rand.Read(secret)
		log.Warn("JWT_SECRET not set: using a random one; forms opened before a restart are refused")
	}
	totpKey := cfg.Auth.TOTPKeyBytes()
	if totpKey == nil { // dev only: config requires TOTP_KEY in production
		log.Warn("TOTP_KEY not set: using a random one; two-step login set up before a restart has to be set up again")
	}
	sender := mailSender(cfg, log)
	var store storage.Store
	switch {
	case cfg.Storage.CredentialsFile != "" && cfg.Storage.Bucket != "":
		if store, err = storage.NewGCS(cfg.Storage.Bucket, cfg.Storage.CredentialsFile); err != nil {
			return fmt.Errorf("image storage: %w", err)
		}
	case cfg.Storage.UploadsDir != "":
		store = storage.Dir{Root: cfg.Storage.UploadsDir, BaseURL: cfg.UploadsURL()}
	case cfg.IsDev():
		store = storage.Dir{Root: "workspace/uploads", BaseURL: cfg.UploadsURL()}
	}
	private := storage.Private{Root: cfg.PrivateDir}
	if private.Root == "" { // dev only: config requires PRIVATE_DIR in production
		private.Root = "workspace/private"
	}
	// The borough of a quote's postcode, from postcodes.io: only when it's set.
	var boroughs web.BoroughFinder
	if cfg.PostcodesURL != "" {
		boroughs = &postcodes.Client{BaseURL: cfg.PostcodesURL}
	}
	repo := repository.NewPostgres(pool)
	// IndexNow: only with a key, which a test site hasn't got.
	var notices *indexnow.Notifier
	var notify func(paths ...string)
	if cfg.IndexNowKey != "" {
		if notices, err = indexnow.New(cfg.IndexNowURL, cfg.SiteURL, cfg.IndexNowKey, log); err != nil {
			return err
		}
		notify = notices.Changed
	}
	log.Info("starting", "env", cfg.Env, "addr", cfg.ListenAddr, "templates", len(views.Names()),
		"queries", len(sqlc.AllQueries), "page_cache", cfg.PageCache, "borough_lookup", boroughs != nil, "uploads", uploadsWhere(store),
		"indexnow", notices != nil)

	srv := &http.Server{
		Addr: cfg.ListenAddr,
		Handler: NewHandler(Deps{Config: cfg, Views: views, DB: pool, Content: repo, Enquiries: repo, Accounts: repo, AdminStore: repo,
			Cache: pageCache, Log: log, Secret: secret, TOTPKey: totpKey, Mail: sender, Store: store, Private: private, Boroughs: boroughs, IndexNow: notices}),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       2 * time.Minute, // image uploads from phones
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
		ErrorLog:          slog.NewLogLogger(handler, slog.LevelWarn),
	}
	ctx, stop := signal.NotifyContext(ctx, syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	go watchSchedule(ctx, repo, pageCache.Purge, notify, log)
	// The forms' emails that couldn't be sent, tried again for about a day.
	go (&services.Outbox{Store: outboxStore{repo}, Mail: sender, From: cfg.Contact.FromEmail, Log: log}).Run(ctx)
	if notices != nil {
		go notices.Run(ctx, indexnow.Settle)
	}
	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()
	select {
	case err := <-errc:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	case <-ctx.Done():
	}
	log.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return srv.Shutdown(shutdownCtx)
}

// uploadsWhere names where the admin's image uploads go, for the start-up log.
func uploadsWhere(s storage.Store) string {
	switch s := s.(type) {
	case storage.Dir:
		return "folder " + s.Root
	case nil:
		return "off"
	}
	return "bucket"
}

// mailSender is how email goes out: through Resend when it has a key, or into the log when it hasn't (development)
// or emails are switched off (MAIL_OFF, a test site), which a production server warns about at every start.
func mailSender(cfg *config.Config, log *slog.Logger) mail.Sender {
	if cfg.Mail.Off && !cfg.IsDev() {
		log.Warn("emails are off (MAIL_OFF): each one is written to this log and nobody receives it; for a test site only")
	}
	if cfg.Mail.ResendAPIKey != "" && !cfg.Mail.Off {
		return &mail.Resend{APIKey: cfg.Mail.ResendAPIKey}
	}
	return mail.Log{Logger: log}
}
