package web

import (
	"errors"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestHandlerServesSPA(t *testing.T) {
	h := Handler()

	tests := []struct {
		path string
		want int
	}{
		{"/", http.StatusOK},
		{"/projects/kes/issues/1", http.StatusOK},
		{"/api/v1/nope", http.StatusNotFound},
		{"/healthz", http.StatusNotFound},
	}
	for _, tc := range tests {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tc.path, nil))
		if rec.Code != tc.want {
			t.Errorf("%s = %d, want %d", tc.path, rec.Code, tc.want)
		}
	}

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if !strings.Contains(rec.Body.String(), "Kestrel") {
		t.Fatalf("index body = %q", rec.Body.String())
	}
}

func TestHandlerFromInvalidFS(t *testing.T) {
	old := subFS
	subFS = func(fs.FS, string) (fs.FS, error) { return nil, errors.New("boom") }
	defer func() { subFS = old }()

	h := handlerFrom(fstest.MapFS{})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("invalid fs = %d", rec.Code)
	}
}
