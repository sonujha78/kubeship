// Package server implements the HTTP API of the Shortly URL shortener.
package server

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"math/big"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"github.com/sonujha78/kubeship/app/internal/store"
)

const (
	codeAlphabet    = "0123456789abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"
	codeLength      = 7
	maxCodeAttempts = 5
	maxBodyBytes    = 1 << 20
	maxURLLength    = 2048
	readyTimeout    = 2 * time.Second
)

// Options configures a Server.
type Options struct {
	// Store is the persistence backend (required).
	Store store.Store
	// BaseURL is the public URL used to build short links.
	BaseURL string
	// Logger receives structured request logs. Nil discards logs.
	Logger *slog.Logger
	// NewCode generates short codes. Nil uses a random generator.
	NewCode func() (string, error)
	// Registry is the Prometheus registry served on /metrics. Nil creates
	// a private one. Sharing a registry lets other components, such as
	// the cache, expose their metrics on the same endpoint.
	Registry *prometheus.Registry
}

// Server is the Shortly HTTP API.
type Server struct {
	store   store.Store
	baseURL string
	logger  *slog.Logger
	newCode func() (string, error)
	metrics *metrics
}

type createRequest struct {
	URL string `json:"url"`
}

type createResponse struct {
	Code     string `json:"code"`
	ShortURL string `json:"short_url"`
	URL      string `json:"url"`
}

// New builds a Server from the given options.
func New(opts Options) *Server {
	logger := opts.Logger
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	newCode := opts.NewCode
	if newCode == nil {
		newCode = randomCode
	}
	return &Server{
		store:   opts.Store,
		baseURL: strings.TrimRight(opts.BaseURL, "/"),
		logger:  logger,
		newCode: newCode,
		metrics: newMetrics(opts.Registry),
	}
}

// Handler returns the HTTP handler with all routes and instrumentation.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/links", s.handleCreate)
	mux.HandleFunc("GET /api/links/{code}/stats", s.handleStats)
	mux.HandleFunc("GET /healthz", s.handleHealth)
	mux.HandleFunc("GET /readyz", s.handleReady)
	mux.Handle("GET /metrics", promhttp.HandlerFor(s.metrics.registry, promhttp.HandlerOpts{}))
	mux.HandleFunc("GET /{code}", s.handleRedirect)
	return s.instrument(mux)
}

func (s *Server) handleCreate(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()

	var req createRequest
	if err := dec.Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "request body must be a JSON object with a single \"url\" field")
		return
	}
	if err := validateURL(req.URL); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	for range maxCodeAttempts {
		code, err := s.newCode()
		if err != nil {
			s.logger.Error("generate code failed", "error", err)
			writeError(w, http.StatusInternalServerError, "internal error")
			return
		}

		err = s.store.Create(r.Context(), store.Link{
			Code:      code,
			URL:       req.URL,
			CreatedAt: time.Now().UTC(),
		})
		if errors.Is(err, store.ErrConflict) {
			continue
		}
		if err != nil {
			s.logger.Error("create link failed", "error", err)
			writeError(w, http.StatusInternalServerError, "internal error")
			return
		}

		s.metrics.created.Inc()
		writeJSON(w, http.StatusCreated, createResponse{
			Code:     code,
			ShortURL: s.baseURL + "/" + code,
			URL:      req.URL,
		})
		return
	}

	s.logger.Error("could not allocate a unique code", "attempts", maxCodeAttempts)
	writeError(w, http.StatusInternalServerError, "could not allocate a unique code")
}

func (s *Server) handleRedirect(w http.ResponseWriter, r *http.Request) {
	code := r.PathValue("code")

	target, err := s.store.Resolve(r.Context(), code)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "link not found")
		return
	}
	if err != nil {
		s.logger.Error("get link failed", "error", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}

	// A failed click count must never block the redirect itself.
	if err := s.store.IncrementClicks(r.Context(), code); err != nil {
		s.logger.Warn("increment clicks failed", "code", code, "error", err)
	}

	s.metrics.redirects.Inc()
	// Redirecting to a stored URL is the purpose of a URL shortener. Targets are
	// restricted to http and https by validateURL when the link is created, and
	// the destination comes from the store, never from this request.
	http.Redirect(w, r, target, http.StatusFound) //nolint:gosec // G710: see comment above

}

func (s *Server) handleStats(w http.ResponseWriter, r *http.Request) {
	link, err := s.store.Get(r.Context(), r.PathValue("code"))
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "link not found")
		return
	}
	if err != nil {
		s.logger.Error("get link failed", "error", err)
		writeError(w, http.StatusInternalServerError, "internal error")
		return
	}
	writeJSON(w, http.StatusOK, link)
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleReady(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), readyTimeout)
	defer cancel()

	if err := s.store.Ping(ctx); err != nil {
		s.logger.Warn("readiness check failed", "error", err)
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "unavailable"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ready"})
}

// instrument records metrics and a structured log line for every request.
func (s *Server) instrument(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}

		next.ServeHTTP(rec, r)

		// r.Pattern is filled in by the mux, so the label has a low
		// cardinality ("/{code}") instead of one value per short code.
		route := routeLabel(r)
		elapsed := time.Since(start)

		s.metrics.requests.WithLabelValues(r.Method, route, strconv.Itoa(rec.status)).Inc()
		s.metrics.duration.WithLabelValues(r.Method, route).Observe(elapsed.Seconds())

		level := slog.LevelInfo
		switch route {
		case "/healthz", "/readyz", "/metrics":
			level = slog.LevelDebug
		}
		s.logger.Log(r.Context(), level, "request",
			"method", r.Method,
			"route", route,
			"status", rec.status,
			"duration_ms", elapsed.Milliseconds(),
		)
	})
}

func routeLabel(r *http.Request) string {
	pattern := r.Pattern
	if i := strings.Index(pattern, " "); i >= 0 {
		pattern = pattern[i+1:]
	}
	if pattern == "" {
		return "unmatched"
	}
	return pattern
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

// Unwrap lets http.ResponseController reach the underlying writer.
func (r *statusRecorder) Unwrap() http.ResponseWriter {
	return r.ResponseWriter
}

func validateURL(raw string) error {
	if raw == "" {
		return errors.New("url is required")
	}
	if len(raw) > maxURLLength {
		return errors.New("url is too long")
	}
	u, err := url.ParseRequestURI(raw)
	if err != nil {
		return errors.New("url is not valid")
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return errors.New("url must use http or https")
	}
	if u.Host == "" {
		return errors.New("url must include a host")
	}
	return nil
}

func randomCode() (string, error) {
	limit := big.NewInt(int64(len(codeAlphabet)))
	buf := make([]byte, codeLength)
	for i := range buf {
		n, err := rand.Int(rand.Reader, limit)
		if err != nil {
			return "", err
		}
		buf[i] = codeAlphabet[n.Int64()]
	}
	return string(buf), nil
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}
