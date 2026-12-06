package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/radryc/kestrel/internal/auth"
	"github.com/radryc/kestrel/internal/config"
	"github.com/radryc/kestrel/internal/domain"
	"github.com/radryc/kestrel/internal/ledger"
	"github.com/radryc/kestrel/internal/service"
	"github.com/radryc/kestrel/internal/store"
	"github.com/radryc/kestrel/internal/store/sqlite"
)

func seedAPI(t *testing.T, c *client) (domain.WorkItem, domain.WorkItem) {
	t.Helper()
	if rec := c.do(http.MethodPost, "/api/v1/projects", `{"key":"kes","name":"Kestrel"}`); rec.Code != http.StatusCreated {
		t.Fatalf("project = %d: %s", rec.Code, rec.Body)
	}
	rec := c.do(http.MethodPost, "/api/v1/projects/kes/issues", `{"title":"Issue","assignee":"alice","priority":"high"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("issue = %d: %s", rec.Code, rec.Body)
	}
	var issue domain.WorkItem
	c.decode(rec, &issue)

	rec = c.do(http.MethodPost, "/api/v1/projects/kes/reviews", `{"title":"Review","reviewKind":"deploy","subjectRef":"guardian://prod/x","risk":"high"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("review = %d: %s", rec.Code, rec.Body)
	}
	var review domain.WorkItem
	c.decode(rec, &review)
	return issue, review
}

func TestAPIHealthMeMetaAndProjects(t *testing.T) {
	c := newClient(t)

	rec := c.do(http.MethodGet, "/healthz", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"status":"ok"`) {
		t.Fatalf("health = %d %s", rec.Code, rec.Body)
	}
	rec = c.do(http.MethodGet, "/api/v1/me", "")
	var me struct {
		Principal string `json:"principal"`
		AuthMode  string `json:"authMode"`
	}
	c.decode(rec, &me)
	if me.Principal != "alice" || me.AuthMode != "dev" {
		t.Fatalf("me = %+v", me)
	}
	rec = c.do(http.MethodGet, "/api/v1/meta", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"name":"kestrel"`) {
		t.Fatalf("meta = %d %s", rec.Code, rec.Body)
	}

	rec = c.do(http.MethodGet, "/api/v1/projects", "")
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != "[]" {
		t.Fatalf("projects = %d %s", rec.Code, rec.Body)
	}
	if rec := c.do(http.MethodPost, "/api/v1/projects", `{`); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad json project = %d", rec.Code)
	}
	if rec := c.do(http.MethodPost, "/api/v1/projects", `{"key":"X","name":"bad"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad key = %d", rec.Code)
	}
	if rec := c.do(http.MethodGet, "/api/v1/projects/ghost", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("missing project = %d", rec.Code)
	}

	issue, review := seedAPI(t, c)
	if rec := c.do(http.MethodGet, "/api/v1/projects/kes/issues?state=open&assignee=alice&limit=1", ""); rec.Code != http.StatusOK {
		t.Fatalf("issue filter = %d: %s", rec.Code, rec.Body)
	}
	if rec := c.do(http.MethodGet, "/api/v1/projects/kes/issues?state=banana", ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad state = %d", rec.Code)
	}
	if rec := c.do(http.MethodGet, "/api/v1/projects/kes/reviews?reviewKind=deploy", ""); rec.Code != http.StatusOK {
		t.Fatalf("review filter = %d", rec.Code)
	}
	if rec := c.do(http.MethodGet, "/api/v1/projects/kes/reviews?reviewKind=nope", ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad review kind = %d", rec.Code)
	}
	if rec := c.do(http.MethodGet, "/api/v1/projects/kes/issues?limit=9999", ""); rec.Code != http.StatusOK {
		t.Fatalf("limit cap = %d", rec.Code)
	}
	if rec := c.do(http.MethodGet, "/api/v1/projects/kes/issues?limit=banana", ""); rec.Code != http.StatusOK {
		t.Fatalf("limit fallback = %d", rec.Code)
	}

	if rec := c.do(http.MethodGet, "/api/v1/issues/"+issue.Ref, ""); rec.Code != http.StatusOK {
		t.Fatalf("issue detail = %d", rec.Code)
	}
	if rec := c.do(http.MethodGet, "/api/v1/reviews/"+review.Ref, ""); rec.Code != http.StatusOK {
		t.Fatalf("review detail = %d", rec.Code)
	}
	if rec := c.do(http.MethodGet, "/api/v1/issues/"+review.Ref, ""); rec.Code != http.StatusNotFound {
		t.Fatalf("review under issue path = %d", rec.Code)
	}
	if rec := c.do(http.MethodGet, "/api/v1/reviews/"+issue.Ref, ""); rec.Code != http.StatusNotFound {
		t.Fatalf("issue under review path = %d", rec.Code)
	}

	if rec := c.do(http.MethodPatch, "/api/v1/issues/"+issue.Ref, `{"title":"New","priority":"urgent"}`); rec.Code != http.StatusOK {
		t.Fatalf("patch issue = %d: %s", rec.Code, rec.Body)
	}
	if rec := c.do(http.MethodPatch, "/api/v1/issues/"+issue.Ref, `{`); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad patch json = %d", rec.Code)
	}
	if rec := c.do(http.MethodPatch, "/api/v1/issues/"+issue.Ref, `{"state":"approved"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad patch state = %d", rec.Code)
	}
	if rec := c.do(http.MethodPatch, "/api/v1/reviews/"+review.Ref, `{"title":"New review"}`); rec.Code != http.StatusOK {
		t.Fatalf("patch review = %d", rec.Code)
	}
	if rec := c.do(http.MethodPatch, "/api/v1/reviews/"+review.Ref, `{"state":"closed"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad review patch state = %d", rec.Code)
	}
	if rec := c.do(http.MethodGet, "/api/v1/issues/ghost", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("missing item = %d", rec.Code)
	}
}

func TestAPICommentsLinksEvents(t *testing.T) {
	c := newClient(t)
	issue, review := seedAPI(t, c)

	if rec := c.do(http.MethodGet, "/api/v1/issues/"+issue.Ref+"/comments", ""); rec.Code != http.StatusOK {
		t.Fatalf("issue comments = %d", rec.Code)
	}
	if rec := c.do(http.MethodPost, "/api/v1/issues/"+issue.Ref+"/comments", `{"body":"hello"}`); rec.Code != http.StatusCreated {
		t.Fatalf("add issue comment = %d: %s", rec.Code, rec.Body)
	}
	if rec := c.do(http.MethodPost, "/api/v1/issues/"+issue.Ref+"/comments", `{`); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad comment json = %d", rec.Code)
	}
	if rec := c.do(http.MethodPost, "/api/v1/issues/"+issue.Ref+"/comments", `{"body":""}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("empty comment = %d", rec.Code)
	}
	if rec := c.do(http.MethodPost, "/api/v1/reviews/"+review.Ref+"/comments", `{"body":"review comment"}`); rec.Code != http.StatusCreated {
		t.Fatalf("add review comment = %d", rec.Code)
	}
	if rec := c.do(http.MethodGet, "/api/v1/issues/"+review.Ref+"/comments", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("comments wrong kind = %d", rec.Code)
	}

	if rec := c.do(http.MethodGet, "/api/v1/issues/"+issue.Ref+"/links", ""); rec.Code != http.StatusOK {
		t.Fatalf("issue links = %d", rec.Code)
	}
	if rec := c.do(http.MethodPost, "/api/v1/issues/"+issue.Ref+"/links", `{"kind":"trace","ref":"trace://abc","label":"trace"}`); rec.Code != http.StatusCreated {
		t.Fatalf("add link = %d: %s", rec.Code, rec.Body)
	}
	if rec := c.do(http.MethodPost, "/api/v1/issues/"+issue.Ref+"/links", `{`); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad link json = %d", rec.Code)
	}
	if rec := c.do(http.MethodPost, "/api/v1/issues/"+issue.Ref+"/links", `{"kind":"nope","ref":"x"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad link kind = %d", rec.Code)
	}
	if rec := c.do(http.MethodPost, "/api/v1/reviews/"+review.Ref+"/links", `{"kind":"deploy","ref":"deploy://prod/x"}`); rec.Code != http.StatusCreated {
		t.Fatalf("add review link = %d", rec.Code)
	}
	if rec := c.do(http.MethodGet, "/api/v1/reviews/"+issue.Ref+"/links", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("links wrong kind = %d", rec.Code)
	}

	if rec := c.do(http.MethodGet, "/api/v1/issues/"+issue.Ref+"/events", ""); rec.Code != http.StatusOK {
		t.Fatalf("issue events = %d", rec.Code)
	}
	if rec := c.do(http.MethodGet, "/api/v1/reviews/"+review.Ref+"/events", ""); rec.Code != http.StatusOK {
		t.Fatalf("review events = %d", rec.Code)
	}
	if rec := c.do(http.MethodGet, "/api/v1/issues/"+review.Ref+"/events", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("events wrong kind = %d", rec.Code)
	}
	if rec := c.do(http.MethodGet, "/api/v1/events?limit=5", ""); rec.Code != http.StatusOK {
		t.Fatalf("recent events = %d", rec.Code)
	}
}

func TestAPIReviewFlowAndErrors(t *testing.T) {
	c := newClient(t)
	issue, review := seedAPI(t, c)

	if rec := c.do(http.MethodPost, "/api/v1/reviews/"+review.Ref+"/checks", `{`); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad check json = %d", rec.Code)
	}
	if rec := c.do(http.MethodPost, "/api/v1/reviews/"+review.Ref+"/checks", `{"name":"plan","status":"nope"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad check status = %d", rec.Code)
	}
	if rec := c.do(http.MethodPost, "/api/v1/reviews/"+review.Ref+"/checks", `{"name":"plan","status":"passing"}`); rec.Code != http.StatusOK {
		t.Fatalf("check = %d", rec.Code)
	}
	if rec := c.do(http.MethodGet, "/api/v1/reviews/"+review.Ref+"/checks", ""); rec.Code != http.StatusOK {
		t.Fatalf("checks = %d", rec.Code)
	}
	if rec := c.do(http.MethodGet, "/api/v1/reviews/"+review.Ref+"/votes", ""); rec.Code != http.StatusOK {
		t.Fatalf("votes = %d", rec.Code)
	}

	if rec := c.do(http.MethodPost, "/api/v1/reviews/"+review.Ref+"/decision", `{`); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad decision json = %d", rec.Code)
	}
	if rec := c.do(http.MethodPost, "/api/v1/reviews/"+review.Ref+"/decision", `{"decision":"maybe"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad decision = %d", rec.Code)
	}
	if rec := c.do(http.MethodPost, "/api/v1/reviews/"+review.Ref+"/decision", `{"decision":"approve"}`); rec.Code != http.StatusOK {
		t.Fatalf("decision = %d: %s", rec.Code, rec.Body)
	}
	if rec := c.do(http.MethodPost, "/api/v1/reviews/"+review.Ref+"/decision", `{"decision":"reject"}`); rec.Code != http.StatusConflict {
		t.Fatalf("second decision = %d", rec.Code)
	}
	if rec := c.do(http.MethodPost, "/api/v1/reviews/"+issue.Ref+"/decision", `{"decision":"approve"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("decision on issue = %d", rec.Code)
	}
	if rec := c.do(http.MethodGet, "/api/v1/reviews/"+issue.Ref+"/checks", ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("checks on issue = %d", rec.Code)
	}
	if rec := c.do(http.MethodGet, "/api/v1/reviews/"+issue.Ref+"/votes", ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("votes on issue = %d", rec.Code)
	}
}

func TestAPIHelpersAndErrors(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/x?state=open,closed", nil)
	states, err := parseStates(req)
	if err != nil || len(states) != 2 {
		t.Fatalf("states = %v, %v", states, err)
	}
	if _, err := parseStates(httptest.NewRequest(http.MethodGet, "/x?state=nope", nil)); err == nil {
		t.Fatal("invalid state should error")
	}
	if got := parseLimit(httptest.NewRequest(http.MethodGet, "/x?limit=9999", nil), 10); got != 500 {
		t.Fatalf("limit cap = %d", got)
	}
	if got := parseLimit(httptest.NewRequest(http.MethodGet, "/x?limit=nope", nil), 10); got != 10 {
		t.Fatalf("limit fallback = %d", got)
	}

	rec := httptest.NewRecorder()
	if err := readJSON(rec, httptest.NewRequest(http.MethodPost, "/", nil), &struct{}{}); err == nil {
		t.Fatal("empty body should fail")
	}
	rec = httptest.NewRecorder()
	if err := readJSON(rec, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"a":1}{"b":2}`)), &struct{}{}); err == nil {
		t.Fatal("multiple objects should fail")
	}
	rec = httptest.NewRecorder()
	if err := readJSON(rec, httptest.NewRequest(http.MethodPost, "/", strings.NewReader(strings.Repeat("x", 2<<20))), &struct{}{}); err == nil {
		t.Fatal("oversized body should fail")
	}

	sw := &statusWriter{ResponseWriter: httptest.NewRecorder()}
	if sw.status() != http.StatusOK {
		t.Fatalf("default status = %d", sw.status())
	}
	if _, err := sw.Write([]byte("x")); err != nil {
		t.Fatal(err)
	}
	if sw.status() != http.StatusOK {
		t.Fatalf("write status = %d", sw.status())
	}
	sw.WriteHeader(http.StatusCreated)
	if sw.status() != http.StatusCreated {
		t.Fatalf("write header status = %d", sw.status())
	}

	if got := principal(httptest.NewRequest(http.MethodGet, "/", nil)); got != "anonymous" {
		t.Fatalf("fallback principal = %q", got)
	}

	st, err := sqlite.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	svc := service.New(st, ledger.Nop{}, false, slog.Default())
	cfg := config.Config{AuthMode: "dev"}
	authr, err := auth.New(context.Background(), cfg, slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	s := New(cfg, svc, slog.Default(), nil, authr)

	// fail mapping covers all branches.
	for _, tc := range []struct {
		err  error
		want int
	}{
		{store.ErrNotFound, http.StatusNotFound},
		{service.ErrValidation, http.StatusBadRequest},
		{service.ErrConflict, http.StatusConflict},
		{errors.New("boom"), http.StatusInternalServerError},
	} {
		rec := httptest.NewRecorder()
		s.fail(rec, httptest.NewRequest(http.MethodGet, "/", nil), tc.err)
		if rec.Code != tc.want {
			t.Errorf("fail(%v) = %d, want %d", tc.err, rec.Code, tc.want)
		}
	}

	// recover converts a panic into a 500.
	rec = httptest.NewRecorder()
	s.recover(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("boom") })).
		ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("recover = %d", rec.Code)
	}

	// New handles a nil logger and nil web handler.
	if h := New(cfg, svc, nil, nil, authr).Handler(); h == nil {
		t.Fatal("nil handler")
	}
}
