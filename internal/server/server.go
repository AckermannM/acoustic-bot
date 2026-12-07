// Package server is acoustic-bot's HTTP surface: the versioned API under
// /api/v1 and the web UI, which talks only to that API.
package server

import (
	"context"
	"encoding/json"
	"io/fs"
	"log/slog"
	"net/http"
)

// Pinger reports whether the database answers.
type Pinger interface {
	Ping(ctx context.Context) error
}

// Options configures the handler.
type Options struct {
	// DB is checked by the health endpoint.
	DB Pinger
	// UI holds the built web UI, with index.html at its root.
	UI fs.FS
	// Version is the running release.
	Version string
	// SourceURL is the source-code link (AGPL-3.0 §13).
	SourceURL string
}

// New returns the root handler.
func New(o Options) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/health", func(w http.ResponseWriter, r *http.Request) {
		if err := o.DB.Ping(r.Context()); err != nil {
			slog.WarnContext(r.Context(), "health check: database unavailable", "err", err)
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "unavailable"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.HandleFunc("GET /api/v1/about", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, about{
			Name:      "acoustic-bot",
			Version:   o.Version,
			Licence:   "AGPL-3.0-or-later",
			SourceURL: o.SourceURL,
		})
	})
	root := http.NewServeMux()
	root.Handle("/api/", jsonErrors(mux))
	root.Handle("/", webUI(o.UI))
	return root
}

// jsonErrors answers requests that api has no route for with a JSON error
// instead of ServeMux's plain-text 404 or 405.
func jsonErrors(api *http.ServeMux) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, pattern := api.Handler(r); pattern != "" {
			api.ServeHTTP(w, r)
			return
		}
		// Let the mux decide between 404 and 405 (and set Allow), then
		// replace its body.
		probe := &statusProbe{header: http.Header{}}
		api.ServeHTTP(probe, r)
		if allow := probe.header.Get("Allow"); allow != "" {
			w.Header().Set("Allow", allow)
		}
		if probe.status == 0 {
			probe.status = http.StatusNotFound
		}
		writeJSON(w, probe.status, apiError{Error: http.StatusText(probe.status)})
	})
}

type statusProbe struct {
	header http.Header
	status int
}

func (p *statusProbe) Header() http.Header         { return p.header }
func (p *statusProbe) Write(b []byte) (int, error) { return len(b), nil }
func (p *statusProbe) WriteHeader(status int)      { p.status = status }

type apiError struct {
	Error string `json:"error"`
}

type about struct {
	Name      string `json:"name"`
	Version   string `json:"version"`
	Licence   string `json:"licence"`
	SourceURL string `json:"sourceUrl"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
