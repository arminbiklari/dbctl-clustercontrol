package web

import (
	"embed"
	"io/fs"
	"net/http"
)

//go:embed static
var staticFiles embed.FS

// ServeUI serves the embedded static web UI.
// All paths not matching a file fall through to index.html (SPA routing).
func ServeUI(w http.ResponseWriter, r *http.Request) {
	sub, err := fs.Sub(staticFiles, "static")
	if err != nil {
		http.Error(w, "UI not available", http.StatusInternalServerError)
		return
	}

	path := r.URL.Path
	if path == "/" || path == "" {
		path = "/index.html"
	}

	// If the specific file doesn't exist, serve index.html for SPA routing.
	if _, err := sub.(fs.StatFS).Stat(path[1:]); err != nil {
		r.URL.Path = "/"
		// Re-serve index.html
		data, readErr := fs.ReadFile(sub, "index.html")
		if readErr != nil {
			http.Error(w, "index.html not found", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Write(data) //nolint:errcheck
		return
	}

	http.FileServer(http.FS(sub)).ServeHTTP(w, r)
}
