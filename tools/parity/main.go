// Command parity compares the old (WordPress) and new sites URL by URL:
// status code, redirect target, and the SEO head (title, description,
// canonical, robots, Open Graph and Twitter tags, H1s and JSON-LD blocks).
//
//	go run ./tools/parity -old https://www.quickwasters.co.uk /blog/ /contact-us/
//	go run ./tools/parity -old https://www.quickwasters.co.uk -sitemap
//
// -new defaults to the website's nginx in development. -sitemap reads every
// URL from the old site's sitemap index. Each request waits -delay first, so
// the live site sees about one a second. Exit status 1 means at least one
// difference.
package main

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"time"

	"golang.org/x/net/html"
)

func main() {
	oldBase := flag.String("old", "", "base URL of the old site (required)")
	newBase := flag.String("new", "http://localhost:8080", "base URL of the new site")
	fromSitemap := flag.Bool("sitemap", false, "compare every URL in the old site's sitemaps")
	index := flag.String("index", "/sitemap.xml", "path of the old site's sitemap index")
	statusOnly := flag.Bool("status", false, "compare status codes and redirects only")
	ignore := flag.String("ignore", "", "comma-separated fields to ignore (e.g. jsonld,og:image)")
	flag.DurationVar(&delay, "delay", time.Second, "pause before each request")
	flag.Parse()

	if *oldBase == "" {
		fmt.Fprintln(os.Stderr, "parity: -old is required")
		os.Exit(2)
	}
	paths := flag.Args()
	if *fromSitemap {
		ps, err := sitemapPaths(*oldBase, *index)
		if err != nil {
			fmt.Fprintln(os.Stderr, "sitemap:", err)
			os.Exit(2)
		}
		paths = append(paths, ps...)
	}
	if len(paths) == 0 {
		fmt.Fprintln(os.Stderr, "usage: parity -old URL [-new URL] [-sitemap] [-index PATH] [-status] [-delay D] [path ...]")
		os.Exit(2)
	}
	skip := map[string]bool{}
	for _, f := range strings.Split(*ignore, ",") {
		if f = strings.TrimSpace(f); f != "" {
			skip[f] = true
		}
	}

	differences := 0
	for _, p := range paths {
		a, errA := fetch(*oldBase, p)
		b, errB := fetch(*newBase, p)
		if errA != nil || errB != nil {
			fmt.Printf("✗ %s\n    old error: %v\n    new error: %v\n", p, errA, errB)
			differences++
			continue
		}
		var diffs []string
		if a.Status != b.Status {
			diffs = append(diffs, fmt.Sprintf("status: %d → %d", a.Status, b.Status))
		}
		if strip(a.Location, *oldBase) != strip(b.Location, *newBase) {
			diffs = append(diffs, fmt.Sprintf("redirect: %q → %q", a.Location, b.Location))
		}
		if !*statusOnly && a.Status == 200 && b.Status == 200 {
			diffs = append(diffs, compare(a.SEO, b.SEO, skip)...)
		}
		if len(diffs) == 0 {
			fmt.Printf("✓ %s\n", p)
			continue
		}
		differences++
		fmt.Printf("✗ %s\n", p)
		for _, d := range diffs {
			fmt.Printf("    %s\n", d)
		}
	}
	fmt.Printf("\n%d of %d URLs differ\n", differences, len(paths))
	if differences > 0 {
		os.Exit(1)
	}
}

type page struct {
	Status   int
	Location string
	SEO      map[string][]string
}

// userAgent is a generic one that names no project.
const userAgent = "Mozilla/5.0 (compatible; page-check/1.0)"

// delay is the pause before each request (-delay).
var delay time.Duration

var client = &http.Client{
	Timeout:       30 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// get makes one request after the pause.
func get(u string) (*http.Response, error) {
	time.Sleep(delay)
	req, err := http.NewRequest("GET", u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	return client.Do(req)
}

func fetch(base, path string) (page, error) {
	resp, err := get(strings.TrimRight(base, "/") + path)
	if err != nil {
		return page{}, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 20<<20))
	if err != nil {
		return page{}, err
	}
	p := page{Status: resp.StatusCode, Location: resp.Header.Get("Location")}
	if strings.Contains(resp.Header.Get("Content-Type"), "html") {
		p.SEO = extract(body)
	}
	return p, nil
}

// strip makes an absolute redirect on either site comparable.
func strip(loc, base string) string {
	if u, err := url.Parse(base); err == nil {
		loc = strings.TrimPrefix(loc, u.Scheme+"://"+u.Host)
	}
	return loc
}

// extract collects the SEO-relevant parts of a page as field → values.
func extract(body []byte) map[string][]string {
	out := map[string][]string{}
	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return out
	}
	var walk func(*html.Node, bool)
	walk = func(n *html.Node, inHead bool) {
		if n.Type == html.ElementNode {
			switch n.Data {
			case "head":
				inHead = true
			case "title":
				if inHead {
					out["title"] = append(out["title"], text(n))
				}
			case "meta":
				key := attr(n, "name")
				if key == "" {
					key = attr(n, "property")
				}
				switch {
				case key == "description", key == "robots", key == "googlebot", key == "keywords",
					strings.HasPrefix(key, "og:"), strings.HasPrefix(key, "twitter:"), strings.HasPrefix(key, "article:"):
					out[key] = append(out[key], attr(n, "content"))
				}
			case "link":
				switch rel := attr(n, "rel"); rel {
				case "canonical":
					out["canonical"] = append(out["canonical"], attr(n, "href"))
				case "alternate":
					if h := attr(n, "hreflang"); h != "" {
						out["alternate:"+h] = append(out["alternate:"+h], attr(n, "href"))
					}
				}
			case "h1":
				out["h1"] = append(out["h1"], text(n))
			case "script":
				if attr(n, "type") == "application/ld+json" {
					out["jsonld"] = append(out["jsonld"], normaliseJSON(text(n)))
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c, inHead)
		}
	}
	walk(doc, false)
	sort.Strings(out["jsonld"]) // order of blocks on the page does not matter
	return out
}

func compare(a, b map[string][]string, skip map[string]bool) []string {
	keys := map[string]bool{}
	for k := range a {
		keys[k] = true
	}
	for k := range b {
		keys[k] = true
	}
	var sorted []string
	for k := range keys {
		if !skip[k] {
			sorted = append(sorted, k)
		}
	}
	sort.Strings(sorted)
	var diffs []string
	for _, k := range sorted {
		va, vb := a[k], b[k]
		if strings.Join(va, "\x00") == strings.Join(vb, "\x00") {
			continue
		}
		if k == "jsonld" {
			diffs = append(diffs, jsonDiff(va, vb)...)
			continue
		}
		diffs = append(diffs, fmt.Sprintf("%s:\n        old %q\n        new %q", k, va, vb))
	}
	return diffs
}

func jsonDiff(a, b []string) []string {
	inB := map[string]bool{}
	for _, s := range b {
		inB[s] = true
	}
	inA := map[string]bool{}
	for _, s := range a {
		inA[s] = true
	}
	var diffs []string
	for _, s := range a {
		if !inB[s] {
			diffs = append(diffs, "jsonld only on old: "+short(s))
		}
	}
	for _, s := range b {
		if !inA[s] {
			diffs = append(diffs, "jsonld only on new: "+short(s))
		}
	}
	return diffs
}

func short(s string) string {
	if len(s) > 600 {
		return s[:600] + "…"
	}
	return s
}

// normaliseJSON re-encodes a JSON-LD block with sorted keys, so formatting
// and key order do not count as differences.
func normaliseJSON(s string) string {
	var v any
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		return "INVALID JSON: " + strings.TrimSpace(s)
	}
	out, _ := json.Marshal(v) // maps marshal with sorted keys
	return string(out)
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if strings.EqualFold(a.Key, key) {
			return a.Val
		}
	}
	return ""
}

func text(n *html.Node) string {
	var sb strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.TextNode {
			sb.WriteString(n.Data)
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return strings.Join(strings.Fields(sb.String()), " ")
}

// sitemapPaths reads the old site's sitemap index and every sitemap it lists.
func sitemapPaths(base, index string) ([]string, error) {
	var idx struct {
		Sitemaps []struct {
			Loc string `xml:"loc"`
		} `xml:"sitemap"`
	}
	if err := getXML(strings.TrimRight(base, "/")+index, &idx); err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var paths []string
	for _, sm := range idx.Sitemaps {
		var set struct {
			URLs []struct {
				Loc string `xml:"loc"`
			} `xml:"url"`
		}
		if err := getXML(sm.Loc, &set); err != nil {
			return nil, err
		}
		for _, u := range set.URLs {
			parsed, err := url.Parse(strings.TrimSpace(u.Loc))
			if err != nil {
				continue
			}
			p := parsed.EscapedPath()
			if p == "" {
				p = "/"
			}
			if parsed.RawQuery != "" {
				p += "?" + parsed.RawQuery
			}
			if !seen[p] {
				seen[p] = true
				paths = append(paths, p)
			}
		}
	}
	return paths, nil
}

func getXML(u string, v any) error {
	resp, err := get(u)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("%s: status %d", u, resp.StatusCode)
	}
	return xml.NewDecoder(resp.Body).Decode(v)
}
