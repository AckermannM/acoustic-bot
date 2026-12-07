package server

import (
	"net/http"

	"github.com/AckermannM/acoustic-bot/internal/access"
)

// NewWithRoute is New plus one extra route that needs p, so tests can check
// the Permission guard before any real endpoint needs a Permission.
func NewWithRoute(o Options, pattern string, p access.Permission, h http.HandlerFunc) http.Handler {
	return newHandler(o, route{pattern, requires(p), func(w http.ResponseWriter, r *http.Request, _ *caller) { h(w, r) }})
}

// RouteNeeds maps each API route's pattern to what it declares it needs:
// "public", "signed-in" or a Permission.
func RouteNeeds(o Options) map[string]string {
	out := map[string]string{}
	for _, rt := range (&api{o: o}).routes() {
		out[rt.pattern] = rt.need.String()
	}
	return out
}
