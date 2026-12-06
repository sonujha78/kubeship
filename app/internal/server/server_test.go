package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sonujha78/kubeship/app/internal/store"
)

// failingStore returns err from Create and Ping, to test error paths.
type failingStore struct {
	store.Store
	err error
}

func (f failingStore) Create(context.Context, store.Link) error { return f.err }
func (f failingStore) Ping(context.Context) error               { return f.err }

func newTestHandler(t *testing.T) http.Handler {
	t.Helper()
	return New(Options{Store: store.NewMemory(), BaseURL: "http://short.test"}).Handler()
}

func do(h http.Handler, method, path, body string) *httptest.ResponseRecorder {
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, reader)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func createLink(t *testing.T, h http.Handler, rawURL string) createResponse {
	t.Helper()
	rec := do(h, http.MethodPost, "/api/links", `{"url":"`+rawURL+`"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create status = %d, want 201, body = %s", rec.Code, rec.Body.String())
	}
	var resp createResponse
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("decode create response: %v", err)
	}
	return resp
}

func TestHealthz(t *testing.T) {
	rec := do(newTestHandler(t), http.MethodGet, "/healthz", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `"status":"ok"`) {
		t.Errorf("body = %s, want status ok", rec.Body.String())
	}
}

func TestReadyz(t *testing.T) {
	t.Run("ready", func(t *testing.T) {
		rec := do(newTestHandler(t), http.MethodGet, "/readyz", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rec.Code)
		}
	})

	t.Run("store down", func(t *testing.T) {
		h := New(Options{Store: failingStore{err: errors.New("db down")}}).Handler()
		rec := do(h, http.MethodGet, "/readyz", "")
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("status = %d, want 503", rec.Code)
		}
	})
}

func TestCreateLink(t *testing.T) {
	h := newTestHandler(t)
	resp := createLink(t, h, "https://example.com/docs")

	if len(resp.Code) != codeLength {
		t.Errorf("code = %q, want length %d", resp.Code, codeLength)
	}
	if resp.ShortURL != "http://short.test/"+resp.Code {
		t.Errorf("short_url = %q, want http://short.test/%s", resp.ShortURL, resp.Code)
	}
	if resp.URL != "https://example.com/docs" {
		t.Errorf("url = %q, want the original url", resp.URL)
	}
}

func TestCreateLinkInvalidURL(t *testing.T) {
	tests := []struct {
		name string
		body string
	}{
		{"missing url", `{}`},
		{"empty url", `{"url":""}`},
		{"not a url", `{"url":"not a url"}`},
		{"ftp scheme", `{"url":"ftp://example.com/file"}`},
		{"javascript scheme", `{"url":"javascript:alert(1)"}`},
		{"no host", `{"url":"http://"}`},
	}
	h := newTestHandler(t)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := do(h, http.MethodPost, "/api/links", tt.body)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400, body = %s", rec.Code, rec.Body.String())
			}
			if !strings.Contains(rec.Body.String(), `"error"`) {
				t.Errorf("body = %s, want an error field", rec.Body.String())
			}
		})
	}
}

func TestCreateLinkBadBody(t *testing.T) {
	tests := map[string]string{
		"not json":      `not json`,
		"unknown field": `{"url":"https://example.com","extra":1}`,
	}
	h := newTestHandler(t)
	for name, body := range tests {
		t.Run(name, func(t *testing.T) {
			rec := do(h, http.MethodPost, "/api/links", body)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400", rec.Code)
			}
		})
	}
}

func TestCreateLinkRetriesOnConflict(t *testing.T) {
	mem := store.NewMemory()
	if err := mem.Create(t.Context(), store.Link{Code: "taken1", URL: "https://old.example.com"}); err != nil {
		t.Fatalf("seed Create() error = %v", err)
	}

	codes := []string{"taken1", "fresh22"}
	next := 0
	h := New(Options{
		Store:   mem,
		BaseURL: "http://short.test",
		NewCode: func() (string, error) {
			code := codes[next]
			next++
			return code, nil
		},
	}).Handler()

	resp := createLink(t, h, "https://example.com")
	if resp.Code != "fresh22" {
		t.Errorf("code = %q, want fresh22 after one conflict", resp.Code)
	}
}

func TestCreateLinkGivesUpAfterTooManyConflicts(t *testing.T) {
	mem := store.NewMemory()
	if err := mem.Create(t.Context(), store.Link{Code: "taken1", URL: "https://old.example.com"}); err != nil {
		t.Fatalf("seed Create() error = %v", err)
	}

	h := New(Options{
		Store:   mem,
		NewCode: func() (string, error) { return "taken1", nil },
	}).Handler()

	rec := do(h, http.MethodPost, "/api/links", `{"url":"https://example.com"}`)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
}

func TestCreateLinkStoreError(t *testing.T) {
	h := New(Options{Store: failingStore{err: errors.New("db down")}}).Handler()
	rec := do(h, http.MethodPost, "/api/links", `{"url":"https://example.com"}`)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
}

func TestRedirectAndStats(t *testing.T) {
	h := newTestHandler(t)
	link := createLink(t, h, "https://example.com/docs")

	for range 2 {
		rec := do(h, http.MethodGet, "/"+link.Code, "")
		if rec.Code != http.StatusFound {
			t.Fatalf("redirect status = %d, want 302", rec.Code)
		}
		if got := rec.Header().Get("Location"); got != "https://example.com/docs" {
			t.Fatalf("Location = %q, want the original url", got)
		}
	}

	rec := do(h, http.MethodGet, "/api/links/"+link.Code+"/stats", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("stats status = %d, want 200", rec.Code)
	}
	var stats store.Link
	if err := json.NewDecoder(rec.Body).Decode(&stats); err != nil {
		t.Fatalf("decode stats: %v", err)
	}
	if stats.Clicks != 2 {
		t.Errorf("clicks = %d, want 2", stats.Clicks)
	}
	if stats.URL != "https://example.com/docs" {
		t.Errorf("url = %q, want the original url", stats.URL)
	}
}

func TestNotFound(t *testing.T) {
	h := newTestHandler(t)
	for _, path := range []string{"/nope123", "/api/links/nope123/stats"} {
		t.Run(path, func(t *testing.T) {
			rec := do(h, http.MethodGet, path, "")
			if rec.Code != http.StatusNotFound {
				t.Fatalf("status = %d, want 404", rec.Code)
			}
		})
	}
}

func TestMethodNotAllowed(t *testing.T) {
	rec := do(newTestHandler(t), http.MethodGet, "/api/links", "")
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want 405", rec.Code)
	}
}

func TestMetricsEndpoint(t *testing.T) {
	h := newTestHandler(t)
	link := createLink(t, h, "https://example.com")
	do(h, http.MethodGet, "/"+link.Code, "")

	rec := do(h, http.MethodGet, "/metrics", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	body := rec.Body.String()

	want := []string{
		`shortly_http_requests_total{method="POST",route="/api/links",status="201"} 1`,
		`shortly_http_requests_total{method="GET",route="/{code}",status="302"} 1`,
		`shortly_links_created_total 1`,
		`shortly_redirects_total 1`,
		`shortly_http_request_duration_seconds_bucket`,
		`go_goroutines`,
	}
	for _, w := range want {
		if !strings.Contains(body, w) {
			t.Errorf("metrics output is missing %q", w)
		}
	}
}

func TestRandomCode(t *testing.T) {
	seen := make(map[string]bool)
	for range 1000 {
		code, err := randomCode()
		if err != nil {
			t.Fatalf("randomCode() error = %v", err)
		}
		if len(code) != codeLength {
			t.Fatalf("code %q has length %d, want %d", code, len(code), codeLength)
		}
		for _, c := range code {
			if !strings.ContainsRune(codeAlphabet, c) {
				t.Fatalf("code %q contains %q outside the alphabet", code, c)
			}
		}
		if seen[code] {
			t.Fatalf("duplicate code %q in 1000 draws", code)
		}
		seen[code] = true
	}
}
