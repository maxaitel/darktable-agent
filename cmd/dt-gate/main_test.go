package main

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
)

func TestPrivateLibrary(t *testing.T) {
	const host = "photos.example.test"
	const team = "test.cloudflareaccess.com"
	const owner = "owner@example.test"
	const audience = "darkroom"
	private, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	encode := base64.RawURLEncoding.EncodeToString
	jwks := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]string{{"kid": "test", "kty": "RSA", "alg": "RS256", "n": encode(private.N.Bytes()), "e": encode(big.NewInt(int64(private.E)).Bytes())}}})
	}))
	defer jwks.Close()
	keys := oidc.NewRemoteKeySet(context.Background(), jwks.URL)
	var visits atomic.Int32
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		visits.Add(1)
		for _, key := range []string{"Cookie", "Origin", "Authorization", "X-Forwarded-For", "Cf-Access-Jwt-Assertion", "Cf-Access-Authenticated-User-Email"} {
			if r.Header.Get(key) != "" {
				t.Errorf("passed through %s", key)
			}
		}
		if r.Host != "localhost" {
			t.Error("unexpected upstream host")
		}
		w.Header().Set("Set-Cookie", "private")
		w.Write([]byte("private photo"))
	}))
	defer backend.Close()
	upstream, _ := url.Parse(backend.URL)
	g, err := newGate(host, owner, team, audience, keys, upstream)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := newGate(host, "a@a.b,b@a.b", team, audience, keys, upstream); err == nil {
		t.Error("allowed multiple owners")
	}
	token := func(replace ...any) string {
		now := time.Now().Unix()
		claims := map[string]any{"iss": "https://" + team, "aud": []string{audience}, "exp": now + 300, "iat": now - 1, "sub": "user", "email": owner, "type": "app"}
		for i := 0; i < len(replace); i += 2 {
			claims[replace[i].(string)] = replace[i+1]
		}
		b, _ := json.Marshal(claims)
		payload := encode([]byte(`{"alg":"RS256","kid":"test","typ":"JWT"}`)) + "." + encode(b)
		hash := sha256.Sum256([]byte(payload))
		sig, err := rsa.SignPKCS1v15(rand.Reader, private, crypto.SHA256, hash[:])
		if err != nil {
			t.Fatal(err)
		}
		return payload + "." + encode(sig)
	}
	valid := token()
	request := func(path, method, assertion, origin string, want int) {
		r := httptest.NewRequest(method, "https://"+host+path, nil)
		r.Header.Set("Cf-Access-Authenticated-User-Email", owner)
		r.Header.Set("Cookie", "CF_Authorization="+valid)
		r.Header.Set("Authorization", "Bearer other")
		r.Header.Set("Cf-Access-Jwt-Assertion", assertion)
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		w := httptest.NewRecorder()
		g.ServeHTTP(w, r)
		if w.Code != want || (want != 200 && strings.Contains(w.Body.String(), "private")) || w.Header().Get("Set-Cookie") != "" {
			t.Fatalf("%s %s -> %d want %d", method, path, w.Code, want)
		}
	}
	for _, bad := range []string{"", "invalid", valid + "aa", token("email", "other@example.test"), token("aud", []string{"other"}), token("exp", 1), token("iss", "https://other.cloudflareaccess.com"), token("sub", ""), token("type", "org"), token("email", "")} {
		request("/api/photos", "GET", bad, "", 403)
	}
	request("/api/imports", "POST", valid, "", 403)
	request("/api/imports", "POST", valid, "https://evil.example", 403)
	for _, path := range []string{"/api/login", "/api/logout", "/api/photos/id/turns", "/api/interrupt"} {
		request(path, "POST", valid, "https://"+host, 404)
	}
	request("/api/account", "GET", valid, "", 404)
	request("/api/session", "GET", valid, "", 200)
	if visits.Load() != 0 {
		t.Fatal("unexpected access to private service")
	}
	request("/api/photos", "GET", valid, "", 200)
	request("/api/imports", "POST", valid, "https://"+host, 200)
	request("/api/photos/id/events", "GET", valid, "", 200)
	if visits.Load() != 3 {
		t.Fatalf("expected 3 forwarded requests, got %d", visits.Load())
	}
	// Only public URLs can cross the gateway without an owner token.
	request("/", "GET", "", "", 302)
	for _, path := range []string{"/api/portfolios", "/api/portfolios/air/preview", "/app", "/assets/main.js", "/api/photos/id/preview", "/api/photos/id/export.jpg", "/api/../air", "/air%2fimages%2fsecret.jpg", "/air/images/secret.jpg", "/air/extra", "/healthz"} {
		request(path, "GET", "", "", 403)
	}
	request("/api/portfolios", "POST", "", "https://"+host, 403)
	request("/api/portfolios", "POST", valid, "https://elsewhere.example", 403)
	request("/air", "POST", "", "https://"+host, 403)
	request("/ground", "DELETE", "", "https://"+host, 403)
	if visits.Load() != 3 {
		t.Fatal("anonymous request reached a private route")
	}
	request("/air", "GET", "", "", 200)
	request("/air/", "GET", "", "", 200)
	request("/ground-2/images/abcdefghijklmnopqrstuvwxyz.jpg", "GET", "", "", 200)
	request("/app", "GET", valid, "", 200)
	request("/api/portfolios", "POST", valid, "https://"+host, 200)
	request("/api/portfolios/air/preview", "GET", valid, "", 200)
	request("/api/portfolios", "GET", valid, "", 200)
	if visits.Load() != 10 {
		t.Fatal("expected portfolio routes to be forwarded")
	}

}
