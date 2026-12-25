// Package portfolio defines the entire anonymous route surface shared by
// the Access gateway and the editor. Everything else stays owner-only.
package portfolio

import (
	"net/http"
	"regexp"
	"strings"
)

var slugRE = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
var imageRE = regexp.MustCompile(`^[a-z2-7]{26,64}\.jpg$`)

func ValidSlug(name string) bool {
	switch name {
	case "api", "app", "assets", "cdn-cgi", "healthz", "admin", "library", "portfolios", "login", "logout":
		return false
	}
	return len(name) <= 64 && slugRE.MatchString(name)
}

// Match rejects aliases and encoded paths before ServeMux canonicalizes them.
func Match(r *http.Request) (slug, file string, ok bool) {
	if (r.Method != "GET" && r.Method != "HEAD") || r.URL.RawPath != "" || !strings.HasPrefix(r.URL.Path, "/") {
		return "", "", false
	}
	slug, rest, _ := strings.Cut(r.URL.Path[1:], "/")
	if !ValidSlug(slug) {
		return "", "", false
	}
	if rest == "" {
		return slug, "", true
	}
	file, ok = strings.CutPrefix(rest, "images/")
	return slug, file, ok && imageRE.MatchString(file)
}
