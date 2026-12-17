package api

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/radryc/kestrel/internal/auth"
	"github.com/radryc/kestrel/internal/buildinfo"
	"github.com/radryc/kestrel/internal/domain"
	"github.com/radryc/kestrel/internal/service"
	"github.com/radryc/kestrel/internal/store"
)

const (
	kindIssue  = domain.KindIssue
	kindReview = domain.KindReview
)

func (s *Server) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "version": buildinfo.Version})
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"principal": principal(r),
		"authMode":  s.cfg.AuthMode,
	})
}

func (s *Server) meta(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"name":      "kestrel",
		"version":   buildinfo.Version,
		"commit":    buildinfo.Commit,
		"builtAt":   buildinfo.BuildTime,
		"authMode":  s.cfg.AuthMode,
		"publicURL": s.cfg.PublicURL,
		"capabilities": []string{
			"projects", "issues", "reviews", "comments", "links", "events",
			"votes", "checks", "inbox", "ledger", "issue-types", "workflows", "oncall",
		},
	})
}

// --- projects ---

func (s *Server) listProjects(w http.ResponseWriter, r *http.Request) {
	projects, err := s.svc.ListProjectsFor(r.Context(), principal(r), s.isAdmin(r))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, projects)
}

func (s *Server) createProject(w http.ResponseWriter, r *http.Request) {
	var in domain.CreateProjectInput
	if err := readJSON(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	p, err := s.svc.CreateProject(r.Context(), principal(r), in)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, p)
}

func (s *Server) getProject(w http.ResponseWriter, r *http.Request) {
	p, err := s.svc.GetProject(r.Context(), r.PathValue("key"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if err := s.authorizeProject(r, p, false); err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) listMembers(w http.ResponseWriter, r *http.Request) {
	members, err := s.svc.ListProjectMembers(r.Context(), r.PathValue("key"), principal(r), s.isAdmin(r))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, members)
}

func (s *Server) addMember(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	project, err := s.svc.GetProject(r.Context(), key)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if err := s.authorizeProjectOwner(r, project); err != nil {
		s.fail(w, r, err)
		return
	}
	var in domain.AddProjectMemberInput
	if err := readJSON(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	m, err := s.svc.AddProjectMember(r.Context(), key, principal(r), in.Principal, in.Role, s.isAdmin(r))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, m)
}

func (s *Server) removeMember(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	project, err := s.svc.GetProject(r.Context(), key)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if err := s.authorizeProjectOwner(r, project); err != nil {
		s.fail(w, r, err)
		return
	}
	if err := s.svc.RemoveProjectMember(r.Context(), key, principal(r), r.PathValue("principal"), s.isAdmin(r)); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// --- work item lists and creation ---

func (s *Server) listItems(kind domain.Kind) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		projectKey := strings.ToLower(strings.TrimSpace(r.PathValue("key")))
		project, err := s.svc.GetProject(r.Context(), projectKey)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		if err := s.authorizeProject(r, project, false); err != nil {
			s.fail(w, r, err)
			return
		}
		states, err := parseStates(r)
		if err != nil {
			writeError(w, http.StatusBadRequest, "bad_request", err.Error())
			return
		}
		filter := store.WorkItemFilter{
			ProjectKey: projectKey,
			States:     states,
			Assignee:   strings.TrimSpace(r.URL.Query().Get("assignee")),
			Limit:      parseLimit(r, 100),
		}
		if kind == kindReview {
			rk := domain.ReviewKind(strings.ToLower(strings.TrimSpace(r.URL.Query().Get("reviewKind"))))
			if rk != "" && !rk.Valid() {
				writeError(w, http.StatusBadRequest, "bad_request", "reviewKind is not valid")
				return
			}
			filter.ReviewKind = rk
		}

		var items []domain.WorkItem
		if kind == kindIssue {
			items, err = s.svc.ListIssues(r.Context(), filter)
		} else {
			items, err = s.svc.ListReviews(r.Context(), filter)
		}
		if err != nil {
			s.fail(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, items)
	}
}

func (s *Server) createItem(kind domain.Kind) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		projectKey := r.PathValue("key")
		project, err := s.svc.GetProject(r.Context(), projectKey)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		if err := s.authorizeProject(r, project, true); err != nil {
			s.fail(w, r, err)
			return
		}
		var in domain.CreateWorkItemInput
		if err := readJSON(w, r, &in); err != nil {
			writeError(w, http.StatusBadRequest, "bad_request", err.Error())
			return
		}
		var item domain.WorkItem
		if kind == kindIssue {
			item, err = s.svc.CreateIssue(r.Context(), principal(r), projectKey, in)
		} else {
			item, err = s.svc.CreateReview(r.Context(), principal(r), projectKey, in)
		}
		if err != nil {
			s.fail(w, r, err)
			return
		}
		writeJSON(w, http.StatusCreated, item)
	}
}

// --- item detail and updates ---

func (s *Server) detail(kind domain.Kind) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := s.authorizeItem(w, r, r.PathValue("id"), kind, false); !ok {
			return
		}
		d, err := s.svc.Detail(r.Context(), r.PathValue("id"))
		if err != nil {
			s.fail(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, d)
	}
}

func (s *Server) patch(kind domain.Kind) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := s.authorizeItem(w, r, r.PathValue("id"), "", true); !ok {
			return
		}
		var in domain.UpdateWorkItemInput
		if err := readJSON(w, r, &in); err != nil {
			writeError(w, http.StatusBadRequest, "bad_request", err.Error())
			return
		}
		var (
			item domain.WorkItem
			err  error
		)
		if kind == kindIssue {
			item, err = s.svc.UpdateIssue(r.Context(), principal(r), r.PathValue("id"), in)
		} else {
			item, err = s.svc.UpdateReview(r.Context(), principal(r), r.PathValue("id"), in)
		}
		if err != nil {
			s.fail(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, item)
	}
}

// --- comments ---

func (s *Server) listComments(w http.ResponseWriter, r *http.Request) {
	if !s.checkKind(w, r, r.PathValue("id"), r.URL.Path) {
		return
	}
	comments, err := s.svc.ListComments(r.Context(), r.PathValue("id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, comments)
}

func (s *Server) addComment(kind domain.Kind) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.ensureKind(w, r, kind) {
			return
		}
		var in domain.AddCommentInput
		if err := readJSON(w, r, &in); err != nil {
			writeError(w, http.StatusBadRequest, "bad_request", err.Error())
			return
		}
		c, err := s.svc.AddComment(r.Context(), principal(r), r.PathValue("id"), in)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		writeJSON(w, http.StatusCreated, c)
	}
}

// --- links ---

func (s *Server) listLinks(w http.ResponseWriter, r *http.Request) {
	if !s.checkKind(w, r, r.PathValue("id"), r.URL.Path) {
		return
	}
	links, err := s.svc.ListLinks(r.Context(), r.PathValue("id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, links)
}

func (s *Server) addLink(kind domain.Kind) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.ensureKind(w, r, kind) {
			return
		}
		var in domain.AddLinkInput
		if err := readJSON(w, r, &in); err != nil {
			writeError(w, http.StatusBadRequest, "bad_request", err.Error())
			return
		}
		l, err := s.svc.AddLink(r.Context(), principal(r), r.PathValue("id"), in)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		writeJSON(w, http.StatusCreated, l)
	}
}

// --- events ---

func (s *Server) listItemEvents(w http.ResponseWriter, r *http.Request) {
	if !s.checkKind(w, r, r.PathValue("id"), r.URL.Path) {
		return
	}
	events, err := s.svc.ListEvents(r.Context(), r.PathValue("id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, events)
}

func (s *Server) recentEvents(w http.ResponseWriter, r *http.Request) {
	events, err := s.svc.RecentEventsFor(r.Context(), principal(r), s.isAdmin(r), parseLimit(r, 50))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, events)
}

// --- reviews ---

func (s *Server) decide(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.authorizeItem(w, r, r.PathValue("id"), "", true); !ok {
		return
	}
	var in domain.DecisionInput
	if err := readJSON(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	item, err := s.svc.DecideReview(r.Context(), principal(r), r.PathValue("id"), in)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) listChecks(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.authorizeItem(w, r, r.PathValue("id"), "", false); !ok {
		return
	}
	checks, err := s.svc.ListChecks(r.Context(), r.PathValue("id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, checks)
}

func (s *Server) upsertCheck(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.authorizeItem(w, r, r.PathValue("id"), "", true); !ok {
		return
	}
	var in domain.UpsertCheckInput
	if err := readJSON(w, r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	c, err := s.svc.UpsertCheck(r.Context(), principal(r), r.PathValue("id"), in)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, c)
}

func (s *Server) listVotes(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.authorizeItem(w, r, r.PathValue("id"), "", false); !ok {
		return
	}
	votes, err := s.svc.ListVotes(r.Context(), r.PathValue("id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, votes)
}

// --- on-call ---

func (s *Server) onCallStatus(w http.ResponseWriter, r *http.Request) {
	if !s.svc.OnCallConfigured() {
		writeJSON(w, http.StatusOK, map[string]any{"configured": false})
		return
	}
	info, err := s.svc.CurrentOnCall(r.Context())
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{
			"configured": true,
			"assignee":   "",
			"error":      err.Error(),
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"configured": true,
		"assignee":   info.Assignee,
		"source":     info.Source,
	})
}

func (s *Server) syncOnCall(w http.ResponseWriter, r *http.Request) {
	res, err := s.svc.SyncOnCallAssignmentsFor(r.Context(), principal(r), principal(r), s.isAdmin(r))
	if err != nil {
		if errors.Is(err, service.ErrOnCallNotConfigured) {
			writeError(w, http.StatusBadRequest, "bad_request", err.Error())
			return
		}
		writeError(w, http.StatusBadGateway, "upstream_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// --- inbox ---

func (s *Server) inbox(w http.ResponseWriter, r *http.Request) {
	inbox, err := s.svc.InboxFor(r.Context(), principal(r), s.isAdmin(r))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, inbox)
}

// --- shared helpers ---

func principal(r *http.Request) string {
	if p := auth.From(r.Context()); p.ID != "" {
		return p.ID
	}
	return "anonymous"
}

func (s *Server) ensureKind(w http.ResponseWriter, r *http.Request, kind domain.Kind) bool {
	_, ok := s.authorizeItem(w, r, r.PathValue("id"), kind, true)
	return ok
}

// checkKind infers the expected kind from the request path.
func (s *Server) checkKind(w http.ResponseWriter, r *http.Request, id, requestPath string) bool {
	kind := kindIssue
	if strings.HasPrefix(requestPath, "/api/v1/reviews/") || strings.HasPrefix(requestPath, "/reviews/") {
		kind = kindReview
	}
	_, ok := s.authorizeItem(w, r, id, kind, false)
	return ok
}

func (s *Server) isAdmin(r *http.Request) bool {
	p := auth.From(r.Context())
	if p.Admin {
		return true
	}
	id := strings.ToLower(strings.TrimSpace(p.ID))
	if id == "" {
		return false
	}
	for _, admin := range s.cfg.AdminPrincipals {
		if strings.ToLower(strings.TrimSpace(admin)) == id {
			return true
		}
	}
	return false
}

func (s *Server) authorizeProject(r *http.Request, project domain.Project, write bool) error {
	if s.isAdmin(r) {
		return nil
	}
	return s.svc.AuthorizeProject(r.Context(), project, principal(r), write)
}

func (s *Server) authorizeProjectOwner(r *http.Request, project domain.Project) error {
	if s.isAdmin(r) {
		return nil
	}
	role, ok, err := s.svc.ProjectRole(r.Context(), project, principal(r))
	if err != nil {
		return err
	}
	if !ok || role != domain.RoleOwner {
		return service.ErrForbidden
	}
	return nil
}

// authorizeItem loads a work item, optionally enforces its kind, and verifies
// that the caller may read (or, when write is true, mutate) its project.
func (s *Server) authorizeItem(w http.ResponseWriter, r *http.Request, idOrRef string, requireKind domain.Kind, write bool) (domain.WorkItem, bool) {
	item, err := s.svc.GetWorkItem(r.Context(), idOrRef)
	if err != nil {
		s.fail(w, r, err)
		return domain.WorkItem{}, false
	}
	project, err := s.svc.GetProject(r.Context(), item.ProjectKey)
	if err != nil {
		s.fail(w, r, err)
		return domain.WorkItem{}, false
	}
	if err := s.authorizeProject(r, project, write); err != nil {
		s.fail(w, r, err)
		return domain.WorkItem{}, false
	}
	if requireKind != "" && item.Kind != requireKind {
		writeError(w, http.StatusNotFound, "not_found", "work item not found")
		return domain.WorkItem{}, false
	}
	return item, true
}

func parseStates(r *http.Request) ([]domain.State, error) {
	var out []domain.State
	for _, raw := range r.URL.Query()["state"] {
		for _, part := range strings.Split(raw, ",") {
			part = strings.ToLower(strings.TrimSpace(part))
			if part == "" {
				continue
			}
			st := domain.State(part)
			if !st.Valid() {
				return nil, fmt.Errorf("state %q is not valid", part)
			}
			out = append(out, st)
		}
	}
	return out, nil
}

func parseLimit(r *http.Request, fallback int) int {
	raw := strings.TrimSpace(r.URL.Query().Get("limit"))
	if raw == "" {
		return fallback
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		return fallback
	}
	if n > 500 {
		return 500
	}
	return n
}
