// Package web embeds the built React SPA.
package web

import (
	"embed"
	"io/fs"
	"net/http"
	"path"
	"strings"
)

//go:embed all:dist
var assets embed.FS

// Handler serves the embedded SPA.
func Handler() http.Handler { return handlerFrom(assets) }

// subFS is a seam for tests.
var subFS = fs.Sub

// handlerFrom serves a SPA from dir "dist" inside fsys.
func handlerFrom(fsys fs.FS) http.Handler {
	sub, err := subFS(fsys, "dist")
	if err != nil {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "web assets unavailable", http.StatusInternalServerError)
		})
	}
	return &spa{root: sub, files: http.FileServerFS(sub)}
}

type spa struct {
	root  fs.FS
	files http.Handler
}

func (h *spa) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	clean := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	if clean == "." || clean == "" {
		clean = "index.html"
	}
	if _, err := fs.Stat(h.root, clean); err != nil {
		if strings.HasPrefix(clean, "api/") || clean == "healthz" {
			http.NotFound(w, r)
			return
		}
		clone := r.Clone(r.Context())
		clone.URL.Path = "/"
		h.files.ServeHTTP(w, clone)
		return
	}
	h.files.ServeHTTP(w, r)
}
