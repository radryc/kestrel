// Package api exposes Kestrel's HTTP surface.
package api

import (
	"errors"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/radryc/kestrel/internal/auth"
	"github.com/radryc/kestrel/internal/config"
	"github.com/radryc/kestrel/internal/service"
	"github.com/radryc/kestrel/internal/store"
)

// Server wires the HTTP routes to the service.
type Server struct {
	cfg  config.Config
	svc  *service.Service
	log  *slog.Logger
	auth auth.Authenticator
	mux  *http.ServeMux
	web  http.Handler
}

// New builds the API server. web may be nil in tests.
func New(cfg config.Config, svc *service.Service, log *slog.Logger, web http.Handler, authr auth.Authenticator) *Server {
	if log == nil {
		log = slog.Default()
	}
	if web == nil {
		web = http.HandlerFunc(http.NotFound)
	}
	s := &Server{cfg: cfg, svc: svc, log: log, auth: authr, mux: http.NewServeMux(), web: web}
	s.routes()
	return s
}

// Handler returns the fully wrapped HTTP handler.
func (s *Server) Handler() http.Handler {
	var h http.Handler = s.mux
	h = s.auth.Middleware(h)
	h = s.recover(h)
	h = s.logRequests(h)
	return h
}

func (s *Server) routes() {
	s.mux.HandleFunc("GET /healthz", s.health)
	s.mux.HandleFunc("GET /auth/login", s.auth.Login)
	s.mux.HandleFunc("GET /auth/callback", s.auth.Callback)
	s.mux.HandleFunc("GET /auth/logout", s.auth.Logout)
	s.mux.HandleFunc("GET /api/v1/me", s.me)
	s.mux.HandleFunc("GET /api/v1/meta", s.meta)

	s.mux.HandleFunc("GET /api/v1/projects", s.listProjects)
	s.mux.HandleFunc("POST /api/v1/projects", s.createProject)
	s.mux.HandleFunc("GET /api/v1/projects/{key}", s.getProject)
	s.mux.HandleFunc("GET /api/v1/projects/{key}/members", s.listMembers)
	s.mux.HandleFunc("POST /api/v1/projects/{key}/members", s.addMember)
	s.mux.HandleFunc("DELETE /api/v1/projects/{key}/members/{principal}", s.removeMember)

	s.mux.HandleFunc("GET /api/v1/projects/{key}/issues", s.listItems(kindIssue))
	s.mux.HandleFunc("POST /api/v1/projects/{key}/issues", s.createItem(kindIssue))
	s.mux.HandleFunc("GET /api/v1/projects/{key}/reviews", s.listItems(kindReview))
	s.mux.HandleFunc("POST /api/v1/projects/{key}/reviews", s.createItem(kindReview))

	s.mux.HandleFunc("GET /api/v1/issues/{id}", s.detail(kindIssue))
	s.mux.HandleFunc("PATCH /api/v1/issues/{id}", s.patch(kindIssue))
	s.mux.HandleFunc("GET /api/v1/issues/{id}/comments", s.listComments)
	s.mux.HandleFunc("POST /api/v1/issues/{id}/comments", s.addComment(kindIssue))
	s.mux.HandleFunc("GET /api/v1/issues/{id}/links", s.listLinks)
	s.mux.HandleFunc("POST /api/v1/issues/{id}/links", s.addLink(kindIssue))
	s.mux.HandleFunc("GET /api/v1/issues/{id}/events", s.listItemEvents)

	s.mux.HandleFunc("GET /api/v1/reviews/{id}", s.detail(kindReview))
	s.mux.HandleFunc("PATCH /api/v1/reviews/{id}", s.patch(kindReview))
	s.mux.HandleFunc("POST /api/v1/reviews/{id}/decision", s.decide)
	s.mux.HandleFunc("GET /api/v1/reviews/{id}/comments", s.listComments)
	s.mux.HandleFunc("POST /api/v1/reviews/{id}/comments", s.addComment(kindReview))
	s.mux.HandleFunc("GET /api/v1/reviews/{id}/links", s.listLinks)
	s.mux.HandleFunc("POST /api/v1/reviews/{id}/links", s.addLink(kindReview))
	s.mux.HandleFunc("GET /api/v1/reviews/{id}/events", s.listItemEvents)
	s.mux.HandleFunc("GET /api/v1/reviews/{id}/checks", s.listChecks)
	s.mux.HandleFunc("POST /api/v1/reviews/{id}/checks", s.upsertCheck)
	s.mux.HandleFunc("GET /api/v1/reviews/{id}/votes", s.listVotes)

	s.mux.HandleFunc("GET /api/v1/inbox", s.inbox)
	s.mux.HandleFunc("GET /api/v1/events", s.recentEvents)
	s.mux.HandleFunc("GET /api/v1/oncall", s.onCallStatus)
	s.mux.HandleFunc("POST /api/v1/oncall/sync", s.syncOnCall)

	s.mux.Handle("/", s.web)
}

// --- middleware ---

func (s *Server) recover(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				s.log.Error("panic", "method", r.Method, "path", r.URL.Path, "panic", rec)
				writeError(w, http.StatusInternalServerError, "internal", "internal server error")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func (s *Server) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w}
		next.ServeHTTP(sw, r)
		if r.URL.Path == "/healthz" {
			return
		}
		s.log.Info("request",
			"method", r.Method,
			"path", r.URL.Path,
			"status", sw.status(),
			"duration", time.Since(start).Round(time.Microsecond).String(),
		)
	})
}

type statusWriter struct {
	http.ResponseWriter
	code int
}

func (w *statusWriter) WriteHeader(code int) {
	w.code = code
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(p []byte) (int, error) {
	if w.code == 0 {
		w.code = http.StatusOK
	}
	return w.ResponseWriter.Write(p)
}

func (w *statusWriter) status() int {
	if w.code == 0 {
		return http.StatusOK
	}
	return w.code
}

// --- helpers ---

func readJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	dec := jsonDecoder(r.Body)
	if err := dec.Decode(dst); err != nil {
		if errors.Is(err, io.EOF) {
			return errors.New("empty request body")
		}
		return err
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return errors.New("request body must contain a single JSON object")
	}
	return nil
}

func (s *Server) fail(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", "not found")
	case errors.Is(err, service.ErrValidation):
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
	case errors.Is(err, service.ErrForbidden):
		writeError(w, http.StatusForbidden, "forbidden", "forbidden")
	case errors.Is(err, service.ErrConflict), errors.Is(err, store.ErrConflict):
		writeError(w, http.StatusConflict, "conflict", err.Error())
	default:
		s.log.Error("request failed", "method", r.Method, "path", r.URL.Path, "error", err)
		writeError(w, http.StatusInternalServerError, "internal", "internal server error")
	}
}
