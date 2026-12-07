package server

import (
	"bytes"
	"errors"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"
)

// webUI serves the built single-page app. Paths that name a file in ui get
// that file; other extension-less paths are client-side routes and get
// index.html. Vite fingerprints everything under assets/, so those files are
// cached for good while index.html is always revalidated.
func webUI(ui fs.FS) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
			return
		}
		name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if name != "" && name != "index.html" {
			if info, err := fs.Stat(ui, name); err == nil && info.Mode().IsRegular() {
				if strings.HasPrefix(name, "assets/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				}
				serveFile(w, r, ui, name, info.ModTime())
				return
			}
			if path.Ext(name) != "" {
				http.NotFound(w, r)
				return
			}
		}
		w.Header().Set("Cache-Control", "no-cache")
		serveFile(w, r, ui, "index.html", time.Time{})
	})
}

func serveFile(w http.ResponseWriter, r *http.Request, ui fs.FS, name string, modTime time.Time) {
	b, err := fs.ReadFile(ui, name)
	if errors.Is(err, fs.ErrNotExist) && name == "index.html" {
		http.Error(w, "The web UI is not part of this build. Build it with `pnpm run build` in web/.", http.StatusServiceUnavailable)
		return
	}
	if err != nil {
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}
	http.ServeContent(w, r, name, modTime, bytes.NewReader(b))
}
