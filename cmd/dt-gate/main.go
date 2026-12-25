// The internet-facing process has no access to the photo catalog, shell, or
// Codex home. Only published galleries are public. A single signed Cloudflare
// Access identity can use the library on the private Compose network.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	"dt/internal/portfolio"
	"github.com/coreos/go-oidc/v3/oidc"
)

type gate struct {
	host, owner string
	verifier    *oidc.IDTokenVerifier
	library     http.Handler
	public      http.Handler
}

func newGate(host, owner, team, audience string, keys oidc.KeySet, editor *url.URL) (*gate, error) {
	hostname := regexp.MustCompile(`^[a-z0-9][a-z0-9.-]+\.[a-z]{2,}$`)
	if !hostname.MatchString(host) || !regexp.MustCompile(`^[a-z0-9-]+\.cloudflareaccess\.com$`).MatchString(team) ||
		!regexp.MustCompile(`^[^@\s,;]+@[^@\s,;]+$`).MatchString(owner) || audience == "" {
		return nil, errors.New("set a single owner email, public hostname, Access team domain and audience")
	}
	issuer := "https://" + team
	if keys == nil {
		keys = oidc.NewRemoteKeySet(oidc.ClientContext(context.Background(), &http.Client{Timeout: 8 * time.Second}), issuer+"/cdn-cgi/access/certs")
	}
	verifier := oidc.NewVerifier(issuer, keys, &oidc.Config{ClientID: audience, SupportedSigningAlgs: []string{oidc.RS256}})
	proxy := &httputil.ReverseProxy{
		Rewrite: func(p *httputil.ProxyRequest) {
			p.SetURL(editor)
			if p.In.URL.Path == "/app" {
				p.Out.URL.Path = "/"
			}
			p.Out.Host = "localhost"
			p.Out.Header = make(http.Header)
			// Access tokens, cookies and user-supplied forwarding headers
			// must never enter the grading container.
			for _, name := range []string{"Content-Type", "Accept", "Range", "If-Range", "If-None-Match"} {
				if value := p.In.Header.Get(name); value != "" {
					p.Out.Header.Set(name, value)
				}
			}
		},
		ModifyResponse: func(res *http.Response) error {
			res.Header.Del("Set-Cookie")
			res.Header.Set("Cache-Control", "private, no-store")
			res.Header.Set("X-Robots-Tag", "noindex, nofollow")
			return nil
		},
	}
	allowed := http.NewServeMux()
	for _, path := range []string{
		"GET /{$}", "GET /app", "GET /assets/{filename}", "GET /aperture.svg",
		"GET /api/portfolios", "POST /api/portfolios", "GET /api/portfolios/{slug}/preview",
		"GET /api/photos", "GET /api/photos/{id}",
		"GET /api/photos/{id}/preview", "GET /api/photos/{id}/run",
		"GET /api/photos/{id}/events", "GET /api/photos/{id}/export.jpg", "GET /api/photos/{id}/export.zip",
		"POST /api/imports", "POST /api/imports/{id}",
		"POST /api/photos/{id}/jobs", "POST /api/photos/{id}/cancel",
		"POST /api/photos/{id}/seen", "POST /api/photos/{id}/edits",
	} {
		allowed.Handle(path, proxy)
	}
	return &gate{host: host, owner: owner, verifier: verifier, library: allowed, public: proxy}, nil
}

func (g *gate) authorize(r *http.Request) bool {
	tokens := r.Header.Values("Cf-Access-Jwt-Assertion")
	if len(tokens) != 1 || len(tokens[0]) > 16384 {
		return false
	}
	token, err := g.verifier.Verify(r.Context(), tokens[0])
	if err != nil || token.Subject == "" {
		return false
	}
	var who struct{ Email, Type string }
	return token.Claims(&who) == nil && who.Type == "app" && strings.EqualFold(who.Email, g.owner)
}

func (g *gate) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.URL.Path == "/healthz" && r.Host == "127.0.0.1:8080" && r.Method == "GET" {
		w.Write([]byte("ok\n"))
		return
	}
	if r.Host != g.host || r.URL.RawPath != "" || strings.ContainsAny(r.URL.Path, "\\%") {
		http.Error(w, "Access denied", http.StatusForbidden)
		return
	}
	if _, _, public := portfolio.Match(r); public {
		g.public.ServeHTTP(w, r)
		return
	}
	// Access can protect /app and the private prefixes while leaving the
	// public slugs on this host. Keep existing root links and hash routes.
	if r.URL.Path == "/" && (r.Method == "GET" || r.Method == "HEAD") && r.Header.Get("Cf-Access-Jwt-Assertion") == "" {
		http.Redirect(w, r, "/app", http.StatusFound)
		return
	}
	// Calls that change state require the exact HTTPS origin, even for the owner.
	origin := r.Header.Get("Origin")
	same := origin == "https://"+g.host
	if (origin != "" && !same) || (r.Method != "GET" && r.Method != "HEAD" && !same) ||
		(r.Header.Get("Sec-Fetch-Site") == "cross-site" && r.URL.Path != "/" && r.URL.Path != "/app") || !g.authorize(r) {
		http.Error(w, "Access denied", http.StatusForbidden)
		return
	}
	if r.URL.Path == "/api/session" && r.Method == "GET" {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"email": g.owner, "hosted": true})
		return
	}
	g.library.ServeHTTP(w, r)
}

func main() {
	editor, _ := url.Parse("http://editor:8080")
	app, err := newGate(os.Getenv("DARKROOM_HOST"), os.Getenv("DARKROOM_OWNER"), os.Getenv("ACCESS_TEAM"), os.Getenv("ACCESS_AUD"), nil, editor)
	if err != nil {
		log.Fatal(err)
	}
	srv := &http.Server{Addr: ":8080", Handler: app, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 4 * time.Minute, IdleTimeout: time.Minute, MaxHeaderBytes: 64 << 10}
	log.Fatal(srv.ListenAndServe())
}
