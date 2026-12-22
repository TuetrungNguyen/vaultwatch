// Package server wires vw-server's HTTP API.
//
// Phase 0 exposes only the health endpoint. Later phases add auth, policy,
// secret engines and the audit middleware (see AGENTS.md §5).
package server

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/TuetrungNguyen/vaultwatch/internal/version"
)

// Config holds server settings.
type Config struct {
	Addr string
}

// HealthResponse is returned by GET /v1/sys/health.
type HealthResponse struct {
	Status  string `json:"status"`
	Version string `json:"version"`
	Commit  string `json:"commit"`
}

// New returns an *http.Server with hardened defaults.
func New(cfg Config) *http.Server {
	return &http.Server{
		Addr:              cfg.Addr,
		Handler:           Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    1 << 16, // 64 KiB
	}
}

// Handler returns the root HTTP handler with all routes and middleware.
func Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/sys/health", handleHealth)
	return securityHeaders(mux)
}

func handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, HealthResponse{
		Status:  "ok",
		Version: version.Version,
		Commit:  version.Commit,
	})
}

// securityHeaders sets headers appropriate for a JSON API that must never be
// cached, framed or content-sniffed.
func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Cache-Control", "no-store")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
		next.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v) // client disconnects are not actionable here
}
