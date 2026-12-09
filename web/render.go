package web

import (
	"bytes"
	"embed"
	"fmt"
	"html/template"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path"
	"strings"
	"sync"
)

//go:embed templates
var templateFiles embed.FS

// Views draws pages with html/template. Each file in templates/pages is parsed
// together with the shared files in templates/layout (the page skeleton with
// the include lines for the website's header and footer, and the SEO head), so
// a page defines only its own blocks. In development the templates are read
// from disk on every request, so edits show at once.
type Views struct {
	fsys   fs.FS
	funcs  template.FuncMap
	reload bool
	log    *slog.Logger

	mu    sync.Mutex
	pages map[string]*template.Template
}

// NewViews loads the embedded templates, or the ones in dir (re-read on every
// request) when dir is set. It fails when a template does not parse.
func NewViews(dir string, funcs template.FuncMap, log *slog.Logger) (*Views, error) {
	v := &Views{funcs: funcs, log: log}
	if dir != "" {
		v.fsys, v.reload = os.DirFS(dir), true
	} else {
		sub, err := fs.Sub(templateFiles, "templates")
		if err != nil {
			return nil, err
		}
		v.fsys = sub
	}
	pages, err := v.parse()
	if err != nil {
		return nil, err
	}
	v.pages = pages
	return v, nil
}

func (v *Views) parse() (map[string]*template.Template, error) {
	shared, err := fs.Glob(v.fsys, "layout/*.html")
	if err != nil {
		return nil, err
	}
	base := template.New("").Funcs(v.funcs)
	if len(shared) > 0 {
		if base, err = base.ParseFS(v.fsys, shared...); err != nil {
			return nil, err
		}
	}
	files, err := fs.Glob(v.fsys, "pages/*.html")
	if err != nil {
		return nil, err
	}
	pages := make(map[string]*template.Template, len(files))
	for _, f := range files {
		t, err := base.Clone()
		if err != nil {
			return nil, err
		}
		if t, err = t.ParseFS(v.fsys, f); err != nil {
			return nil, err
		}
		pages[path.Base(f)] = t
	}
	return pages, nil
}

// Names lists the page templates.
func (v *Views) Names() []string {
	v.mu.Lock()
	defer v.mu.Unlock()
	names := make([]string, 0, len(v.pages))
	for n := range v.pages {
		names = append(names, n)
	}
	return names
}

func (v *Views) page(name string) (*template.Template, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.reload {
		pages, err := v.parse()
		if err != nil {
			return nil, err
		}
		v.pages = pages
	}
	t, ok := v.pages[name]
	if !ok {
		return nil, fmt.Errorf("no page template %q", name)
	}
	return t, nil
}

// Render draws a whole page: the "layout" template of the page's set.
func (v *Views) Render(w http.ResponseWriter, status int, page string, data any) {
	v.RenderBlock(w, status, page, "layout", data)
}

// RenderBlock draws one named block of a page's set, such as a form for HTMX.
// The page is drawn into a buffer first, so a template error gives a plain
// 500 instead of half a page.
func (v *Views) RenderBlock(w http.ResponseWriter, status int, page, block string, data any) {
	var buf bytes.Buffer
	t, err := v.page(page)
	if err == nil {
		err = t.ExecuteTemplate(&buf, block, data)
	}
	if err != nil {
		if v.log != nil {
			v.log.Error("render", "page", page, "block", block, "err", err)
		}
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = buf.WriteTo(w)
}

// includeTarget is the shape of a website part address an include line may name.
func includeTarget(p string) bool {
	if !strings.HasPrefix(p, "/parts/") || !strings.HasSuffix(p, ".html") || strings.Contains(p, "..") {
		return false
	}
	for _, c := range strings.TrimPrefix(p, "/parts/") {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '.' || c == '/') {
			return false
		}
	}
	return true
}

// Include writes an nginx SSI include line for one of the website's shared
// parts. html/template drops comments written in a template, so the line is
// printed through this function instead.
func Include(p string) (template.HTML, error) {
	if !includeTarget(p) {
		return "", fmt.Errorf("include: %q is not a part address", p)
	}
	return template.HTML(`<!--# include virtual="` + p + `" -->`), nil
}
