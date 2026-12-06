package api

import (
	"context"
	"encoding/json"
	"io"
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
	"github.com/radryc/kestrel/internal/store/sqlite"
)

type client struct {
	t         *testing.T
	h         http.Handler
	principal string
}

func newClient(t *testing.T) *client {
	t.Helper()
	st, err := sqlite.Open(":memory:")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc := service.New(st, ledger.Nop{}, false, slog.Default())
	cfg := config.Config{AuthMode: "dev"}
	authr, err := auth.New(context.Background(), cfg, slog.Default())
	if err != nil {
		t.Fatalf("auth: %v", err)
	}
	h := New(cfg, svc, slog.Default(), nil, authr).Handler()
	return &client{t: t, h: h, principal: "alice"}
}

func (c *client) do(method, path, body string) *httptest.ResponseRecorder {
	c.t.Helper()
	var r io.Reader
	if body != "" {
		r = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, r)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Kestrel-Principal", c.principal)
	rec := httptest.NewRecorder()
	c.h.ServeHTTP(rec, req)
	return rec
}

func (c *client) decode(rec *httptest.ResponseRecorder, dst any) {
	c.t.Helper()
	if err := json.Unmarshal(rec.Body.Bytes(), dst); err != nil {
		c.t.Fatalf("decode %s: %v (body %s)", rec.Body.String(), err, rec.Body.String())
	}
}

func TestIssueAndReviewLifecycle(t *testing.T) {
	c := newClient(t)

	rec := c.do(http.MethodPost, "/api/v1/projects", `{"key":"kes","name":"Kestrel"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create project = %d: %s", rec.Code, rec.Body)
	}
	var project domain.Project
	c.decode(rec, &project)
	if project.Key != "kes" {
		t.Fatalf("project = %+v", project)
	}

	rec = c.do(http.MethodPost, "/api/v1/projects/kes/issues",
		`{"title":"Broken deploy","priority":"high","assignee":"alice","labels":["backend","backend"]}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create issue = %d: %s", rec.Code, rec.Body)
	}
	var issue domain.WorkItem
	c.decode(rec, &issue)
	if issue.Ref != "KES-1" && issue.Ref != "kes-1" {
		t.Fatalf("issue ref = %q", issue.Ref)
	}
	if len(issue.Labels) != 1 || issue.Labels[0] != "backend" {
		t.Fatalf("labels = %v", issue.Labels)
	}

	rec = c.do(http.MethodPost, "/api/v1/issues/"+issue.Ref+"/comments", `{"body":"on it"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("comment = %d: %s", rec.Code, rec.Body)
	}

	rec = c.do(http.MethodGet, "/api/v1/issues/"+issue.Ref, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("get issue = %d: %s", rec.Code, rec.Body)
	}
	var detail service.WorkItemDetail
	c.decode(rec, &detail)
	if detail.Item.ID != issue.ID || len(detail.Comments) != 1 || len(detail.Events) != 2 {
		t.Fatalf("detail = %+v", detail)
	}

	rec = c.do(http.MethodPost, "/api/v1/projects/kes/reviews",
		`{"title":"Rollback payments","reviewKind":"deploy","subjectRef":"guardian://prod/payments","risk":"high"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create review = %d: %s", rec.Code, rec.Body)
	}
	var review domain.WorkItem
	c.decode(rec, &review)
	if review.Kind != domain.KindReview || review.Ref == issue.Ref {
		t.Fatalf("review = %+v", review)
	}

	rec = c.do(http.MethodPost, "/api/v1/reviews/"+review.Ref+"/checks", `{"name":"guardian/plan","status":"failing","detail":"drift"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("check = %d: %s", rec.Code, rec.Body)
	}

	rec = c.do(http.MethodPost, "/api/v1/reviews/"+review.Ref+"/decision", `{"decision":"approve","comment":"blast radius is fine"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("decision = %d: %s", rec.Code, rec.Body)
	}
	var decided domain.WorkItem
	c.decode(rec, &decided)
	if decided.State != domain.StateApproved || decided.Decision != "approve" || len(decided.Votes) != 1 {
		t.Fatalf("decided = %+v", decided)
	}

	rec = c.do(http.MethodGet, "/api/v1/inbox", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("inbox = %d: %s", rec.Code, rec.Body)
	}
	var inbox domain.Inbox
	c.decode(rec, &inbox)
	if len(inbox.Assigned) != 1 {
		t.Fatalf("assigned = %+v", inbox.Assigned)
	}
}

func TestValidationAndKindIsolation(t *testing.T) {
	c := newClient(t)
	if rec := c.do(http.MethodPost, "/api/v1/projects", `{"key":"K","name":"x"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid project key = %d", rec.Code)
	}
	if rec := c.do(http.MethodGet, "/api/v1/projects/ghost", ""); rec.Code != http.StatusNotFound {
		t.Fatalf("missing project = %d", rec.Code)
	}

	c.do(http.MethodPost, "/api/v1/projects", `{"key":"kes","name":"Kestrel"}`)
	rec := c.do(http.MethodPost, "/api/v1/projects/kes/issues", `{"title":"An issue"}`)
	var issue domain.WorkItem
	c.decode(rec, &issue)

	if rec := c.do(http.MethodGet, "/api/v1/reviews/"+issue.Ref, ""); rec.Code != http.StatusNotFound {
		t.Fatalf("review endpoint for issue = %d", rec.Code)
	}
	if rec := c.do(http.MethodPost, "/api/v1/reviews/"+issue.Ref+"/decision", `{"decision":"approve"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("decision on issue = %d", rec.Code)
	}
}

func TestUnauthorizedInTokenMode(t *testing.T) {
	st, err := sqlite.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	svc := service.New(st, ledger.Nop{}, false, slog.Default())
	cfg := config.Config{AuthMode: "token", Token: "secret"}
	authr, err := auth.New(context.Background(), cfg, slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	h := New(cfg, svc, slog.Default(), nil, authr).Handler()

	req := httptest.NewRequest(http.MethodGet, "/api/v1/projects", nil)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthorized = %d", rec.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/v1/projects", nil)
	req.Header.Set("Authorization", "Bearer secret")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("authorized = %d: %s", rec.Code, rec.Body)
	}
}

func TestInboxReturnsEmptyArrays(t *testing.T) {
	c := newClient(t)
	rec := c.do(http.MethodGet, "/api/v1/inbox", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("inbox = %d: %s", rec.Code, rec.Body)
	}
	var body struct {
		Assigned       json.RawMessage `json:"assigned"`
		ReviewQueue    json.RawMessage `json:"reviewQueue"`
		FailingChecks  json.RawMessage `json:"failingChecks"`
		RecentActivity json.RawMessage `json:"recentActivity"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	for name, raw := range map[string]json.RawMessage{
		"assigned": body.Assigned, "reviewQueue": body.ReviewQueue,
		"failingChecks": body.FailingChecks, "recentActivity": body.RecentActivity,
	} {
		if string(raw) != "[]" {
			t.Fatalf("%s = %s, want []", name, raw)
		}
	}
}
