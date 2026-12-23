// Package webui serves the built frontend embedded in the binary.
//
// The Dockerfile copies web/dist into dist/ before `go build`. In a plain checkout dist/
// holds only .gitkeep, and the handler serves a note instead.
package webui

import (
	"embed"
	"errors"
	"io/fs"
	"net/http"
	"path"
	"strings"
)

//go:embed all:dist
var embedded embed.FS

// Embedded returns the embedded build.
func Embedded() fs.FS {
	sub, err := fs.Sub(embedded, "dist")
	if err != nil {
		panic(err) // "dist" is a constant path that always exists in the embed
	}
	return sub
}

const notBuilt = "Ship It! server is running, but the frontend isn't built.\n" +
	"Run: cd web && npm run build, or use docker compose up --build.\n"

// Handler serves files from fsys. A path that isn't a file gets index.html, so client-side
// routes work. Without index.html it serves a plain-text note.
func Handler(fsys fs.FS) http.Handler {
	files := http.FileServerFS(fsys)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		index, err := fs.ReadFile(fsys, "index.html")
		if errors.Is(err, fs.ErrNotExist) {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			_, _ = w.Write([]byte(notBuilt))
			return
		}
		if err != nil {
			http.Error(w, "frontend unavailable", http.StatusInternalServerError)
			return
		}

		name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if name != "" && name != "index.html" {
			if info, err := fs.Stat(fsys, name); err == nil && !info.IsDir() {
				if strings.HasPrefix(name, "assets/") {
					// Vite fingerprints everything under assets/.
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				}
				files.ServeHTTP(w, r)
				return
			}
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(index)
	})
}
