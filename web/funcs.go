package web

import (
	"errors"
	"html/template"
	"math"
	"reflect"
	"strconv"
	"strings"
	"time"
)

// Funcs are the template functions.
//
//	include "/parts/header.html" -> the SSI include line for a website part
//	dict "a" 1 "b" 2           -> map[string]any{"a": 1, "b": 2}
//	list 1 2 3                 -> []any{1, 2, 3}
//	add 1 2 / sub 3 1 / mod 7 3
//	lower "Ab"                 -> "ab"
//	default "x" .Value         -> .Value, or "x" when .Value is empty
//	money 1250.5               -> "£1,250.50" (whole pounds print as "£60")
//	plural n "post" "posts"    -> "post" when n is 1, else "posts"
//	hasPrefix "/blog/" .Path   -> strings.HasPrefix(.Path, "/blog/")
//	hasSuffix ".jpg" .URL      -> strings.HasSuffix(.URL, ".jpg")
//	replace s old new          -> strings.ReplaceAll
//	seq 3                      -> [0 1 2]
//	ternary c a b              -> a when c is true, else b
//	localdate t layout         -> t in the site's time zone, formatted
//	dateord t                  -> "January 2nd, 2006" in the site's time zone
//	imgset url                 -> srcset of the image's WebP variants, or "" when it has none
func Funcs(tz *time.Location, images ImageVariants) template.FuncMap {
	if tz == nil {
		tz = time.UTC
	}
	return template.FuncMap{
		"include": Include,
		"dict":    dict,
		"list":    func(v ...any) []any { return v },
		"add":     func(a, b int) int { return a + b },
		"sub":     func(a, b int) int { return a - b },
		"mod":     func(a, b int) int { return a % b },
		"lower":   strings.ToLower,
		"default": func(def, v any) any {
			if v == nil || reflect.ValueOf(v).IsZero() {
				return def
			}
			return v
		},
		"money": money,
		"plural": func(n int, one, many string) string {
			if n == 1 {
				return one
			}
			return many
		},
		"hasPrefix": func(prefix, s string) bool { return strings.HasPrefix(s, prefix) },
		"hasSuffix": func(suffix, s string) bool { return strings.HasSuffix(s, suffix) },
		"replace":   func(s, old, new string) string { return strings.ReplaceAll(s, old, new) },
		"seq": func(n int) []int {
			s := make([]int, max(n, 0))
			for i := range s {
				s[i] = i
			}
			return s
		},
		"ternary": func(cond bool, a, b any) any {
			if cond {
				return a
			}
			return b
		},
		"localdate": func(t time.Time, layout string) string { return t.In(tz).Format(layout) },
		"dateord": func(t time.Time) string {
			t = t.In(tz)
			return t.Format("January ") + ordinal(t.Day()) + t.Format(", 2006")
		},
		"imgset": images.Srcset,
		// The blog's icons (icons.go): one by name, or a category's.
		"icon":    func(name string) template.HTML { return blogIcons[name] },
		"caticon": categoryIcon,
	}
}

func dict(kv ...any) (map[string]any, error) {
	if len(kv)%2 != 0 {
		return nil, errors.New("dict: odd number of arguments")
	}
	m := make(map[string]any, len(kv)/2)
	for i := 0; i < len(kv); i += 2 {
		k, ok := kv[i].(string)
		if !ok {
			return nil, errors.New("dict: keys must be strings")
		}
		m[k] = kv[i+1]
	}
	return m, nil
}

// money formats an amount in pounds: "£60", "£1,250.50", "-£5".
func money(v float64) string {
	sign := ""
	if v < 0 {
		sign, v = "-", -v
	}
	pence := int64(math.Round(v * 100))
	whole := strconv.FormatInt(pence/100, 10)
	for i := len(whole) - 3; i > 0; i -= 3 {
		whole = whole[:i] + "," + whole[i:]
	}
	s := sign + "£" + whole
	if p := pence % 100; p != 0 {
		s += "." + strconv.FormatInt(100+p, 10)[1:]
	}
	return s
}

// ImageVariants derives the responsive WebP variants of stored image URLs:
// <url>.w640.webp, .w1080.webp and .w1920.webp, written next to the original
// by the uploader. Until every stored image has them (Enabled is false), no
// srcset is printed, so browsers never ask for a missing file.
type ImageVariants struct {
	Enabled bool
	Prefix  string // only URLs under this prefix have variants (the storage's public URL)
}

// VariantWidths are the widths every stored image is resized to.
var VariantWidths = []int{640, 1080, 1920}

// Srcset returns the srcset for url, or "" when it has no variants.
func (v ImageVariants) Srcset(url string) string {
	if !v.Enabled || v.Prefix == "" || !strings.HasPrefix(url, v.Prefix) {
		return ""
	}
	parts := make([]string, len(VariantWidths))
	for i, w := range VariantWidths {
		parts[i] = url + ".w" + strconv.Itoa(w) + ".webp " + strconv.Itoa(w) + "w"
	}
	return strings.Join(parts, ", ")
}

// ordinal formats a day of the month: 1st, 2nd, 3rd, 4th, 11th.
func ordinal(n int) string {
	suffix := "th"
	if n%100 < 11 || n%100 > 13 {
		switch n % 10 {
		case 1:
			suffix = "st"
		case 2:
			suffix = "nd"
		case 3:
			suffix = "rd"
		}
	}
	return strconv.Itoa(n) + suffix
}
