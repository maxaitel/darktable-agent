// dt-web is a local, single-user adapter. There is no public Codex RPC endpoint.
package main

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"dt/internal/portfolio"
	"golang.org/x/sync/singleflight"
)

//go:embed static/aperture.svg static/client.js
var files embed.FS

var frontend fs.FS

type server struct {
	c                   *codex
	work, state         string
	mu                  sync.Mutex
	writers             sync.Map // photo IDs with a foreground write in progress
	foreground          sync.Mutex
	portfolioWrite      sync.Mutex
	active              *stream
	loginID, loginError string
	queue               *queue
	renders             singleflight.Group
	headless            bool
	revision            atomic.Uint64
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx); err != nil {
		log.Fatal(err)
	}
}

func run(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	if frontend == nil {
		return errors.New("missing web UI: build with make web or use Docker Compose")
	}
	work, err := os.Getwd()
	if err != nil {
		return err
	}
	if os.Getenv("DT_HOME") == "" || os.Getenv("CODEX_HOME") == "" {
		return errors.New("use Docker Compose with dedicated DT_HOME and CODEX_HOME volumes")
	}
	s := &server{work: work, state: filepath.Join(os.Getenv("DT_HOME"), "web"), headless: os.Getenv("DT_HEADLESS") == "1"}
	if err := os.MkdirAll(s.state, 0700); err != nil {
		return err
	}
	origin := os.Getenv("DT_FRONTEND_ORIGIN")
	if origin != "" {
		u, err := url.Parse(origin)
		if err != nil || !local(u.Hostname()) || (u.Scheme != "http" && u.Scheme != "https") || origin != u.Scheme+"://"+u.Host {
			return errors.New("DT_FRONTEND_ORIGIN must be a loopback http(s) origin without a trailing slash")
		}
	}
	s.c, err = startCodex(ctx, s.notify)
	if err != nil {
		return err
	}
	if err := s.upgradePhotos(ctx); err != nil {
		return fmt.Errorf("prepare saved grades: %w", err)
	}
	if err := s.startQueue(ctx); err != nil {
		return fmt.Errorf("open library queue: %w", err)
	}
	addr := os.Getenv("DT_WEB_ADDR")
	if addr == "" {
		addr = "127.0.0.1:8787"
	}
	h := http.Server{
		Addr: addr, Handler: s.handler(origin),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       5 * time.Minute,
		IdleTimeout:       time.Minute,
		BaseContext:       func(net.Listener) context.Context { return ctx },
	}
	done := make(chan error, 1)
	go func() { done <- h.ListenAndServe() }()
	log.Printf("Darkroom listening on %s", addr)
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
	case <-s.c.done:
		if ctx.Err() == nil {
			err = errors.New("Codex app-server exited")
		}
	}
	cancel()
	shutdown, end := context.WithTimeout(context.Background(), 20*time.Second)
	defer end()
	h.Shutdown(shutdown)
	s.queue.workers.Wait()
	exec.CommandContext(shutdown, "dt", "stop").Run()
	return err
}

func local(host string) bool { return host == "127.0.0.1" || host == "localhost" || host == "::1" }

func (s *server) handler(devOrigin string) http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok\n")) })
	if !s.headless {
		m.HandleFunc("GET /api/session", s.account)
		m.HandleFunc("GET /api/account", s.account)
		m.HandleFunc("POST /api/login", s.login)
		m.HandleFunc("POST /api/login/cancel", s.cancelLogin)
		m.HandleFunc("POST /api/logout", s.logout)
		m.HandleFunc("POST /api/photos/{id}/turns", s.changePhoto(s.turn))
		m.HandleFunc("POST /api/photos/{id}/interrupt", s.withPhoto(s.interrupt))
		m.HandleFunc("POST /api/photos", s.upload)
	}
	m.HandleFunc("POST /api/imports", s.beginImport)
	m.HandleFunc("POST /api/imports/{id}", s.chunk)
	m.HandleFunc("POST /api/photos/{id}/jobs", s.changePhoto(s.enqueue))
	m.HandleFunc("POST /api/photos/{id}/seen", s.withPhoto(s.markSeen))
	m.HandleFunc("POST /api/photos/{id}/cancel", s.withPhoto(s.cancelJob))
	m.HandleFunc("GET /api/photos/{id}/events", s.withPhoto(s.watchJob))
	m.HandleFunc("GET /api/photos", s.list)
	m.HandleFunc("GET /api/portfolios", s.listPortfolios)
	m.HandleFunc("POST /api/portfolios", s.savePortfolio)
	m.HandleFunc("GET /api/portfolios/{slug}/preview", s.previewPortfolio)
	m.HandleFunc("GET /api/photos/{id}", s.withPhoto(s.info))
	m.HandleFunc("GET /api/photos/{id}/run", s.withPhoto(s.latestRun))
	m.HandleFunc("GET /api/photos/{id}/preview", s.withPhoto(s.preview))
	m.HandleFunc("GET /api/photos/{id}/export.jpg", s.withPhoto(s.export))
	m.HandleFunc("GET /api/photos/{id}/export.zip", s.withPhoto(s.exportOriginal))
	m.HandleFunc("POST /api/photos/{id}/edits", s.changePhoto(s.edit))
	for _, path := range []string{"aperture.svg", "client.js"} {
		m.HandleFunc("GET /"+path, func(w http.ResponseWriter, r *http.Request) { http.ServeFileFS(w, r, files, "static/"+path) })
	}
	if frontend != nil {
		m.Handle("GET /", http.FileServerFS(frontend))
	} else {
		// Source-only Go tests exercise the same routing rules without building the UI.
		m.HandleFunc("GET /", http.NotFound)
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Cache-Control", "no-store")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' blob: data:; form-action 'self'; frame-ancestors 'none'; base-uri 'none'; object-src 'none'")
		h.Set("Cross-Origin-Resource-Policy", "same-origin")
		h.Add("Vary", "Origin")
		host := r.Host
		if a, _, err := net.SplitHostPort(host); err == nil {
			host = a
		}
		if !local(host) {
			fail(w, 403, "local host required")
			return
		}
		if slug, file, public := portfolio.Match(r); public {
			s.publicPortfolio(w, r, slug, file)
			return
		}
		origin := r.Header.Get("Origin")
		if origin != "" && origin == devOrigin {
			h.Set("Access-Control-Allow-Origin", devOrigin)
			h.Set("Access-Control-Allow-Headers", "Content-Type, If-None-Match")
			h.Set("Access-Control-Expose-Headers", "ETag")
			h.Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
			if r.Method == "OPTIONS" {
				w.WriteHeader(204)
				return
			}
		} else if (origin != "" && origin != "http://"+r.Host) || r.Header.Get("Sec-Fetch-Site") == "cross-site" {
			fail(w, 403, "origin denied")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 30*time.Minute)
		defer cancel()
		m.ServeHTTP(w, r.WithContext(ctx))
	})
}

func respond(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, status int, reason any) {
	respond(w, status, object{"error": fmt.Sprint(reason)})
}

func decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<10))
	if err != nil || json.Unmarshal(b, dst) != nil {
		fail(w, 400, "expected a JSON object up to 64 KiB")
		return false
	}
	return true
}

func (s *server) account(w http.ResponseWriter, r *http.Request) {
	acc, err := s.c.account(r.Context())
	if err != nil {
		fail(w, 502, "Codex account request failed. Verify your connection and device-code permissions.")
		return
	}
	s.mu.Lock()
	status := object{"account": acc, "pending": s.loginID != "", "error": s.loginError}
	s.mu.Unlock()
	respond(w, 200, status)
}

func (s *server) login(w http.ResponseWriter, r *http.Request) {
	var out struct {
		LoginID string `json:"loginId"`
		URL     string `json:"verificationUrl"`
		Code    string `json:"userCode"`
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	if err := s.c.call(ctx, "account/login/start", object{"type": "chatgptDeviceCode"}, &out); err != nil {
		fail(w, 502, "Codex account request failed. Verify your connection and device-code permissions.")
		return
	}
	if out.LoginID == "" || out.Code == "" || !strings.HasPrefix(out.URL, "https://auth.openai.com/") {
		fail(w, 502, "invalid device login response")
		return
	}
	s.mu.Lock()
	s.loginID, s.loginError = out.LoginID, ""
	s.mu.Unlock()
	respond(w, 200, object{"verificationUrl": out.URL, "userCode": out.Code})
}

func (s *server) cancelLogin(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	id := s.loginID
	s.loginID, s.loginError = "", ""
	s.mu.Unlock()
	if id != "" {
		if err := s.c.call(r.Context(), "account/login/cancel", object{"loginId": id}, nil); err != nil {
			fail(w, 502, "Codex account request failed. Verify your connection and device-code permissions.")
			return
		}
	}
	respond(w, 200, object{})
}

func (s *server) logout(w http.ResponseWriter, r *http.Request) {
	if err := s.c.call(r.Context(), "account/logout", object{}, nil); err != nil {
		fail(w, 502, "Codex account request failed. Verify your connection and device-code permissions.")
		return
	}
	respond(w, 200, object{})
}
