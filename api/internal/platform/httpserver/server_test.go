package httpserver_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/VascoDuart/loja-da-quinta/api/internal/health"
	"github.com/VascoDuart/loja-da-quinta/api/internal/httpapi"
	"github.com/VascoDuart/loja-da-quinta/api/internal/platform/config"
	"github.com/VascoDuart/loja-da-quinta/api/internal/platform/httpserver"
)

type fakeDB struct{ err error }

func (f fakeDB) Ping(context.Context) error { return f.err }

func newTestServer(t *testing.T, dbErr error) *httptest.Server {
	t.Helper()
	cfg, err := config.FromLookup(func(k string) (string, bool) {
		if k == "DATABASE_URL" {
			return "postgres://app:x@localhost:5432/loja", true
		}
		return "", false
	})
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	h, err := httpserver.NewHandler(cfg, log, httpapi.New(health.NewHandler(fakeDB{dbErr}, log, "test"), nil, nil, nil, nil, nil, nil), httpserver.Security{})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv
}

func get(t *testing.T, url string) (*http.Response, map[string]any) {
	t.Helper()
	res, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	var body map[string]any
	_ = json.NewDecoder(res.Body).Decode(&body)
	return res, body
}

func TestHealthz(t *testing.T) {
	srv := newTestServer(t, nil)
	res, body := get(t, srv.URL+"/api/v1/healthz")
	if res.StatusCode != 200 || body["status"] != "ok" {
		t.Fatalf("status = %d, body = %v", res.StatusCode, body)
	}
	if res.Header.Get("X-Request-ID") == "" {
		t.Error("missing X-Request-ID")
	}
	if res.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Error("missing security headers")
	}
}

func TestReadyzWithDatabaseDown(t *testing.T) {
	srv := newTestServer(t, errors.New("connection refused"))
	res, body := get(t, srv.URL+"/api/v1/readyz")
	if res.StatusCode != 503 {
		t.Fatalf("status = %d", res.StatusCode)
	}
	if ct := res.Header.Get("Content-Type"); ct != "application/problem+json" {
		t.Errorf("Content-Type = %q", ct)
	}
	if body["instance"] != res.Header.Get("X-Request-ID") {
		t.Errorf("instance should be the request ID: %v", body)
	}
}

func TestUnknownPathReturnsProblem(t *testing.T) {
	srv := newTestServer(t, nil)
	res, body := get(t, srv.URL+"/api/v1/does-not-exist")
	if res.StatusCode != 404 || res.Header.Get("Content-Type") != "application/problem+json" {
		t.Fatalf("status = %d, Content-Type = %q", res.StatusCode, res.Header.Get("Content-Type"))
	}
	if body["title"] != "Not Found" {
		t.Errorf("body = %v", body)
	}
}

// ASVS 7.1.1: a request refused by the OpenAPI validator is logged without
// the refused value, which may be a password.
func TestValidationLogOmitsValues(t *testing.T) {
	cfg, err := config.FromLookup(func(k string) (string, bool) {
		if k == "DATABASE_URL" {
			return "postgres://app:x@localhost:5432/loja", true
		}
		return "", false
	})
	if err != nil {
		t.Fatal(err)
	}
	var logs strings.Builder
	log := slog.New(slog.NewTextHandler(&logs, nil))
	h, err := httpserver.NewHandler(cfg, log, httpapi.New(health.NewHandler(fakeDB{}, log, "test"), nil, nil, nil, nil, nil, nil), httpserver.Security{})
	if err != nil {
		t.Fatal(err)
	}
	secret := strings.Repeat("s", 200) // over the contract's 128 characters
	body := `{"email":"ana@loja.test","password":"` + secret + `"}`
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-CSRF", "1")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
	if !strings.Contains(logs.String(), "validação OpenAPI") {
		t.Fatalf("the refusal was not logged: %s", logs.String())
	}
	if strings.Contains(logs.String(), "ssssssssss") {
		t.Errorf("the log has the refused value: %s", logs.String())
	}
	if !strings.Contains(logs.String(), "/password") {
		t.Errorf("the log should still say which field failed: %s", logs.String())
	}
}
