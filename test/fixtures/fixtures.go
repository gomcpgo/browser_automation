// Package fixtures serves the local test page used by the integration tests and
// by the terminal serve-fixtures mode.
package fixtures

import (
	"embed"
	"net/http"
	"strings"
)

//go:embed testpage.html frame.html strict.html strict.js controls.html frames.html editor.html popup.html
var files embed.FS

// Handler serves the fixture page plus a small JSON API endpoint.
func Handler() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("/api/test", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"items":[{"id":1,"name":"alpha"},{"id":2,"name":"beta"}],"ok":true}`))
	})

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		var name string
		switch r.URL.Path {
		case "/", "/testpage.html":
			name = "testpage.html"
		case "/frame.html":
			name = "frame.html"
		case "/strict.html":
			name = "strict.html"
			w.Header().Set("Content-Security-Policy",
				"default-src 'none'; script-src 'self'; style-src 'none'; require-trusted-types-for 'script'; trusted-types 'none'")
		case "/strict.js":
			name = "strict.js"
		case "/controls.html":
			name = "controls.html"
		case "/frames.html":
			name = "frames.html"
		case "/editor.html":
			name = "editor.html"
		case "/popup.html":
			name = "popup.html"
		default:
			http.NotFound(w, r)
			return
		}
		data, err := files.ReadFile(name)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		contentType := "text/html; charset=utf-8"
		if strings.HasSuffix(name, ".js") {
			contentType = "text/javascript; charset=utf-8"
		}
		w.Header().Set("Content-Type", contentType)
		w.Write(data)
	})

	return mux
}
