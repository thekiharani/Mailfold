package server

import (
	"io/fs"
	"net/http"
	"path"
	"strings"
)

const csp = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; " +
	// Remote images are allowed here only because the sandboxed email iframe inherits this policy;
	// that iframe applies its own stricter CSP and blocks them unless the user opts in.
	"img-src 'self' data: https:; font-src 'self' data:; connect-src 'self'; " +
	"frame-ancestors 'none'; base-uri 'self'; form-action 'self'"

// spaHandler serves a built single-page app: real files as-is, everything else as index.html.
func spaHandler(fsys fs.FS) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		h := w.Header()
		h.Set("Content-Security-Policy", csp)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")

		name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if name == "" {
			name = "index.html"
		}
		if st, err := fs.Stat(fsys, name); err != nil || st.IsDir() {
			if strings.HasPrefix(name, "assets/") || path.Ext(name) != "" {
				http.NotFound(w, r) // missing static file: don't mask it with the app shell
				return
			}
			name = "index.html" // client-side route
		}

		if _, err := fs.Stat(fsys, "index.html"); err != nil {
			http.Error(w, "UI not built: run `make web-build`", http.StatusServiceUnavailable)
			return
		}

		if strings.HasPrefix(name, "assets/") {
			h.Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			h.Set("Cache-Control", "no-cache")
		}
		http.ServeFileFS(w, r, fsys, name)
	})
}
