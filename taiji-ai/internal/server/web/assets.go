package web

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"io/fs"
	"net/http"
	"strings"
	"sync"
)

//go:embed all:dist
var distFS embed.FS

var (
	uiBuildOnce sync.Once
	uiBuildID   string
)

// embeddedUIBuildID returns a short content hash of the embedded dist/index.html.
// Because Vite embeds content-hashed asset filenames into index.html, this value
// changes deterministically whenever the bundled web UI is rebuilt.
func embeddedUIBuildID() string {
	uiBuildOnce.Do(func() {
		data, err := fs.ReadFile(distFS, "dist/index.html")
		if err != nil || len(data) == 0 {
			return
		}
		sum := sha256.Sum256(data)
		uiBuildID = hex.EncodeToString(sum[:6])
	})
	return uiBuildID
}

func spaHandler() http.Handler {
	sub, err := fs.Sub(distFS, "dist")
	if err != nil {
		return http.NotFoundHandler()
	}
	fileServer := http.FileServer(http.FS(sub))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			http.NotFound(w, r)
			return
		}
		path := strings.TrimPrefix(r.URL.Path, "/")
		if path == "" || path == "index.html" {
			serveIndex(sub, w, r)
			return
		}
		f, err := sub.Open(path)
		if err != nil {
			if strings.HasPrefix(path, "assets/") {
				http.NotFound(w, r)
				return
			}
			serveIndex(sub, w, r)
			return
		}
		_ = f.Close()
		if strings.HasPrefix(path, "assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		fileServer.ServeHTTP(w, r)
	})
}

func serveIndex(fsys fs.FS, w http.ResponseWriter, r *http.Request) {
	data, err := fs.ReadFile(fsys, "index.html")
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate")
	w.Header().Set("Pragma", "no-cache")
	w.Header().Set("Expires", "0")
	if build := embeddedUIBuildID(); build != "" {
		w.Header().Set("X-Taiji-UI-Build", build)
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}
