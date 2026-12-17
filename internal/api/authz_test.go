package api

import (
	"context"
	"encoding/json"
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

func TestProjectObjectAuthorizationAndMembership(t *testing.T) {
	c := newClient(t)
	owner, outsider := "alice", "bob"
	c.principal = owner

	rec := c.do(http.MethodPost, "/api/v1/projects", `{"key":"alpha","name":"Alpha"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create project = %d: %s", rec.Code, rec.Body)
	}

	rec = c.do(http.MethodPost, "/api/v1/projects/alpha/issues",
		`{"title":"Owner issue","body":"secret","assignee":"alice"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create issue = %d: %s", rec.Code, rec.Body)
	}
	var issue domain.WorkItem
	c.decode(rec, &issue)

	rec = c.do(http.MethodPost, "/api/v1/projects/alpha/reviews",
		`{"title":"Owner review","reviewKind":"deploy","subjectRef":"guardian://prod/x","risk":"high"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create review = %d: %s", rec.Code, rec.Body)
	}
	var review domain.WorkItem
	c.decode(rec, &review)

	// Assign an issue to the outsider before they have any membership. It must
	// stay hidden from their inbox until they are added to the project.
	rec = c.do(http.MethodPost, "/api/v1/projects/alpha/issues",
		`{"title":"Assigned to bob","assignee":"bob"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create assigned issue = %d: %s", rec.Code, rec.Body)
	}

	// --- non-member is denied by default ---
	c.principal = outsider

	rec = c.do(http.MethodGet, "/api/v1/projects", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("outsider list projects = %d: %s", rec.Code, rec.Body)
	}
	var projects []domain.Project
	c.decode(rec, &projects)
	if len(projects) != 0 {
		t.Fatalf("outsider projects = %+v, want empty", projects)
	}

	for _, tc := range []struct {
		method, path, body string
		want               int
	}{
		{http.MethodGet, "/api/v1/projects/alpha", "", http.StatusForbidden},
		{http.MethodGet, "/api/v1/projects/alpha/issues", "", http.StatusForbidden},
		{http.MethodPost, "/api/v1/projects/alpha/issues", `{"title":"bad"}`, http.StatusForbidden},
		{http.MethodGet, "/api/v1/projects/alpha/reviews", "", http.StatusForbidden},
		{http.MethodPost, "/api/v1/projects/alpha/reviews", `{"title":"bad","reviewKind":"code"}`, http.StatusForbidden},
		{http.MethodGet, "/api/v1/issues/" + issue.Ref, "", http.StatusForbidden},
		{http.MethodPatch, "/api/v1/issues/" + issue.Ref, `{"title":"hijacked"}`, http.StatusForbidden},
		{http.MethodGet, "/api/v1/issues/" + issue.Ref + "/comments", "", http.StatusForbidden},
		{http.MethodPost, "/api/v1/issues/" + issue.Ref + "/comments", `{"body":"bad"}`, http.StatusForbidden},
		{http.MethodGet, "/api/v1/issues/" + issue.Ref + "/links", "", http.StatusForbidden},
		{http.MethodPost, "/api/v1/issues/" + issue.Ref + "/links", `{"kind":"trace","ref":"trace://x"}`, http.StatusForbidden},
		{http.MethodGet, "/api/v1/issues/" + issue.Ref + "/events", "", http.StatusForbidden},
		{http.MethodGet, "/api/v1/reviews/" + review.Ref, "", http.StatusForbidden},
		{http.MethodPatch, "/api/v1/reviews/" + review.Ref, `{"title":"hijacked"}`, http.StatusForbidden},
		{http.MethodPost, "/api/v1/reviews/" + review.Ref + "/decision", `{"decision":"reject"}`, http.StatusForbidden},
		{http.MethodGet, "/api/v1/reviews/" + review.Ref + "/comments", "", http.StatusForbidden},
		{http.MethodPost, "/api/v1/reviews/" + review.Ref + "/comments", `{"body":"bad"}`, http.StatusForbidden},
		{http.MethodGet, "/api/v1/reviews/" + review.Ref + "/links", "", http.StatusForbidden},
		{http.MethodPost, "/api/v1/reviews/" + review.Ref + "/links", `{"kind":"deploy","ref":"deploy://x"}`, http.StatusForbidden},
		{http.MethodGet, "/api/v1/reviews/" + review.Ref + "/events", "", http.StatusForbidden},
		{http.MethodGet, "/api/v1/reviews/" + review.Ref + "/checks", "", http.StatusForbidden},
		{http.MethodPost, "/api/v1/reviews/" + review.Ref + "/checks", `{"name":"plan","status":"passing"}`, http.StatusForbidden},
		{http.MethodGet, "/api/v1/reviews/" + review.Ref + "/votes", "", http.StatusForbidden},
		{http.MethodGet, "/api/v1/projects/alpha/members", "", http.StatusForbidden},
		{http.MethodPost, "/api/v1/projects/alpha/members", `{"principal":"carol","role":"viewer"}`, http.StatusForbidden},
	} {
		rec := c.do(tc.method, tc.path, tc.body)
		if rec.Code != tc.want {
			t.Errorf("%s %s = %d, want %d: %s", tc.method, tc.path, rec.Code, tc.want, rec.Body)
		}
	}

	rec = c.do(http.MethodGet, "/api/v1/inbox", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("outsider inbox = %d: %s", rec.Code, rec.Body)
	}
	var inbox domain.Inbox
	c.decode(rec, &inbox)
	if len(inbox.Assigned) != 0 || len(inbox.ReviewQueue) != 0 || len(inbox.FailingChecks) != 0 || len(inbox.RecentActivity) != 0 {
		t.Fatalf("outsider inbox leaked data: %+v", inbox)
	}
	rec = c.do(http.MethodGet, "/api/v1/events", "")
	var events []domain.Event
	c.decode(rec, &events)
	if len(events) != 0 {
		t.Fatalf("outsider recent events = %+v, want empty", events)
	}

	// Owner's records were not modified by the denied attempts.
	c.principal = owner
	rec = c.do(http.MethodGet, "/api/v1/issues/"+issue.Ref, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("owner detail = %d: %s", rec.Code, rec.Body)
	}
	var detail service.WorkItemDetail
	c.decode(rec, &detail)
	if detail.Item.Title != "Owner issue" || detail.Item.State != domain.StateOpen ||
		len(detail.Comments) != 0 || len(detail.Links) != 0 {
		t.Fatalf("denied mutations changed issue: %+v", detail)
	}
	rec = c.do(http.MethodGet, "/api/v1/reviews/"+review.Ref, "")
	c.decode(rec, &detail)
	if detail.Item.State != domain.StateOpen || detail.Item.Decision != "" {
		t.Fatalf("denied decision changed review: %+v", detail.Item)
	}

	// --- viewer can read but not write ---
	rec = c.do(http.MethodPost, "/api/v1/projects/alpha/members",
		`{"principal":"bob","role":"viewer"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("add viewer = %d: %s", rec.Code, rec.Body)
	}
	var member domain.ProjectMember
	c.decode(rec, &member)
	if member.Principal != outsider || member.Role != domain.RoleViewer {
		t.Fatalf("member = %+v", member)
	}

	c.principal = outsider
	rec = c.do(http.MethodGet, "/api/v1/projects", "")
	c.decode(rec, &projects)
	if len(projects) != 1 || projects[0].Key != "alpha" {
		t.Fatalf("member projects = %+v", projects)
	}
	for _, path := range []string{
		"/api/v1/projects/alpha",
		"/api/v1/projects/alpha/issues",
		"/api/v1/projects/alpha/reviews",
		"/api/v1/projects/alpha/members",
		"/api/v1/issues/" + issue.Ref,
		"/api/v1/issues/" + issue.Ref + "/comments",
		"/api/v1/issues/" + issue.Ref + "/links",
		"/api/v1/issues/" + issue.Ref + "/events",
		"/api/v1/reviews/" + review.Ref,
		"/api/v1/reviews/" + review.Ref + "/comments",
		"/api/v1/reviews/" + review.Ref + "/links",
		"/api/v1/reviews/" + review.Ref + "/events",
		"/api/v1/reviews/" + review.Ref + "/checks",
		"/api/v1/reviews/" + review.Ref + "/votes",
	} {
		if rec := c.do(http.MethodGet, path, ""); rec.Code != http.StatusOK {
			t.Errorf("viewer GET %s = %d: %s", path, rec.Code, rec.Body)
		}
	}

	rec = c.do(http.MethodGet, "/api/v1/inbox", "")
	c.decode(rec, &inbox)
	if len(inbox.Assigned) != 1 || inbox.Assigned[0].Ref != "alpha-3" {
		t.Fatalf("viewer inbox assigned = %+v", inbox.Assigned)
	}
	if len(inbox.ReviewQueue) != 1 {
		t.Fatalf("viewer inbox review queue = %+v", inbox.ReviewQueue)
	}

	for _, tc := range []struct {
		method, path, body string
		want               int
	}{
		{http.MethodPost, "/api/v1/projects/alpha/issues", `{"title":"bad"}`, http.StatusForbidden},
		{http.MethodPatch, "/api/v1/issues/" + issue.Ref, `{"title":"bad"}`, http.StatusForbidden},
		{http.MethodPost, "/api/v1/issues/" + issue.Ref + "/comments", `{"body":"bad"}`, http.StatusForbidden},
		{http.MethodPost, "/api/v1/issues/" + issue.Ref + "/links", `{"kind":"trace","ref":"trace://x"}`, http.StatusForbidden},
		{http.MethodPost, "/api/v1/reviews/" + review.Ref + "/checks", `{"name":"plan","status":"passing"}`, http.StatusForbidden},
		{http.MethodPost, "/api/v1/reviews/" + review.Ref + "/decision", `{"decision":"approve"}`, http.StatusForbidden},
		{http.MethodPost, "/api/v1/projects/alpha/members", `{"principal":"carol","role":"viewer"}`, http.StatusForbidden},
		{http.MethodDelete, "/api/v1/projects/alpha/members/bob", "", http.StatusForbidden},
	} {
		rec := c.do(tc.method, tc.path, tc.body)
		if rec.Code != tc.want {
			t.Errorf("viewer %s %s = %d, want %d: %s", tc.method, tc.path, rec.Code, tc.want, rec.Body)
		}
	}

	// --- maintainer can mutate work items but not membership ---
	c.principal = owner
	rec = c.do(http.MethodPost, "/api/v1/projects/alpha/members",
		`{"principal":"bob","role":"maintainer"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("promote maintainer = %d: %s", rec.Code, rec.Body)
	}
	c.principal = outsider

	if rec := c.do(http.MethodPost, "/api/v1/projects/alpha/issues", `{"title":"Bob issue"}`); rec.Code != http.StatusCreated {
		t.Fatalf("maintainer create issue = %d: %s", rec.Code, rec.Body)
	}
	if rec := c.do(http.MethodPatch, "/api/v1/issues/"+issue.Ref, `{"title":"Updated by bob","state":"in_progress"}`); rec.Code != http.StatusOK {
		t.Fatalf("maintainer patch = %d: %s", rec.Code, rec.Body)
	}
	if rec := c.do(http.MethodPost, "/api/v1/issues/"+issue.Ref+"/comments", `{"body":"maintainer comment"}`); rec.Code != http.StatusCreated {
		t.Fatalf("maintainer comment = %d: %s", rec.Code, rec.Body)
	}
	if rec := c.do(http.MethodPost, "/api/v1/issues/"+issue.Ref+"/links", `{"kind":"trace","ref":"trace://bob"}`); rec.Code != http.StatusCreated {
		t.Fatalf("maintainer link = %d: %s", rec.Code, rec.Body)
	}
	if rec := c.do(http.MethodPost, "/api/v1/reviews/"+review.Ref+"/checks", `{"name":"plan","status":"passing"}`); rec.Code != http.StatusOK {
		t.Fatalf("maintainer check = %d: %s", rec.Code, rec.Body)
	}
	if rec := c.do(http.MethodPost, "/api/v1/projects/alpha/members", `{"principal":"carol","role":"viewer"}`); rec.Code != http.StatusForbidden {
		t.Fatalf("maintainer add member = %d, want 403", rec.Code)
	}

	// Review transition state machine: decision endpoint only allows open
	// reviews and generic PATCH may not set review workflow state.
	rec = c.do(http.MethodPost, "/api/v1/reviews/"+review.Ref+"/decision", `{"decision":"approve"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("maintainer decision = %d: %s", rec.Code, rec.Body)
	}
	var decided domain.WorkItem
	c.decode(rec, &decided)
	if decided.State != domain.StateApproved || decided.DecidedBy != outsider {
		t.Fatalf("decided = %+v", decided)
	}
	if rec := c.do(http.MethodPost, "/api/v1/reviews/"+review.Ref+"/decision", `{"decision":"reject"}`); rec.Code != http.StatusConflict {
		t.Fatalf("second decision = %d, want 409", rec.Code)
	}
	if rec := c.do(http.MethodPatch, "/api/v1/reviews/"+review.Ref, `{"state":"rejected"}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("review state patch = %d, want 400: %s", rec.Code, rec.Body)
	}
	c.principal = owner
	rec = c.do(http.MethodGet, "/api/v1/reviews/"+review.Ref, "")
	c.decode(rec, &detail)
	if detail.Item.State != domain.StateApproved || detail.Item.Decision != "approve" {
		t.Fatalf("review state changed after rejected patch: %+v", detail.Item)
	}

	// --- owner manages membership; removal revokes access ---
	rec = c.do(http.MethodGet, "/api/v1/projects/alpha/members", "")
	var members []domain.ProjectMember
	c.decode(rec, &members)
	if len(members) != 2 {
		t.Fatalf("members = %+v, want owner + maintainer", members)
	}
	if rec := c.do(http.MethodDelete, "/api/v1/projects/alpha/members/alice", ""); rec.Code != http.StatusConflict {
		t.Fatalf("remove creator = %d, want 409", rec.Code)
	}
	if rec := c.do(http.MethodDelete, "/api/v1/projects/alpha/members/bob", ""); rec.Code != http.StatusNoContent {
		t.Fatalf("remove member = %d: %s", rec.Code, rec.Body)
	}
	c.principal = outsider
	if rec := c.do(http.MethodGet, "/api/v1/projects/alpha", ""); rec.Code != http.StatusForbidden {
		t.Fatalf("removed member project = %d, want 403", rec.Code)
	}
	if rec := c.do(http.MethodGet, "/api/v1/issues/"+issue.Ref, ""); rec.Code != http.StatusForbidden {
		t.Fatalf("removed member issue = %d, want 403", rec.Code)
	}
	rec = c.do(http.MethodGet, "/api/v1/projects", "")
	c.decode(rec, &projects)
	if len(projects) != 0 {
		t.Fatalf("removed member projects = %+v", projects)
	}
}

func TestCrossProjectIsolationAndAdminBypass(t *testing.T) {
	c := newClient(t)
	c.principal = "alice"
	if rec := c.do(http.MethodPost, "/api/v1/projects", `{"key":"alpha","name":"Alpha"}`); rec.Code != http.StatusCreated {
		t.Fatalf("alice project = %d", rec.Code)
	}
	rec := c.do(http.MethodPost, "/api/v1/projects/alpha/issues", `{"title":"Alice issue","assignee":"alice"}`)
	var aliceIssue domain.WorkItem
	c.decode(rec, &aliceIssue)

	c.principal = "bob"
	if rec := c.do(http.MethodPost, "/api/v1/projects", `{"key":"beta","name":"Beta"}`); rec.Code != http.StatusCreated {
		t.Fatalf("bob project = %d", rec.Code)
	}
	rec = c.do(http.MethodPost, "/api/v1/projects/beta/issues", `{"title":"Bob issue","assignee":"bob"}`)
	var bobIssue domain.WorkItem
	c.decode(rec, &bobIssue)

	// Each owner sees only their own project, work items and events.
	for _, tc := range []struct {
		principal string
		project   string
		other     string
		issue     domain.WorkItem
	}{
		{"alice", "alpha", "beta", aliceIssue},
		{"bob", "beta", "alpha", bobIssue},
	} {
		c.principal = tc.principal
		rec := c.do(http.MethodGet, "/api/v1/projects", "")
		var projects []domain.Project
		c.decode(rec, &projects)
		if len(projects) != 1 || projects[0].Key != tc.project {
			t.Fatalf("%s projects = %+v", tc.principal, projects)
		}
		if rec := c.do(http.MethodGet, "/api/v1/projects/"+tc.other, ""); rec.Code != http.StatusForbidden {
			t.Fatalf("%s other project = %d", tc.principal, rec.Code)
		}
		if rec := c.do(http.MethodGet, "/api/v1/issues/"+tc.issue.Ref, ""); rec.Code != http.StatusOK {
			t.Fatalf("%s own issue = %d", tc.principal, rec.Code)
		}
		rec = c.do(http.MethodGet, "/api/v1/events", "")
		var events []domain.Event
		c.decode(rec, &events)
		if len(events) == 0 {
			t.Fatalf("%s events empty", tc.principal)
		}
		for _, ev := range events {
			if ev.WorkItemID != tc.issue.ID {
				t.Fatalf("%s saw event for another project: %+v", tc.principal, ev)
			}
		}
		rec = c.do(http.MethodGet, "/api/v1/inbox", "")
		var inbox domain.Inbox
		c.decode(rec, &inbox)
		if len(inbox.Assigned) != 1 || inbox.Assigned[0].ID != tc.issue.ID {
			t.Fatalf("%s inbox assigned = %+v", tc.principal, inbox.Assigned)
		}
		for _, ev := range inbox.RecentActivity {
			if ev.WorkItemID != tc.issue.ID {
				t.Fatalf("%s inbox saw another project's activity: %+v", tc.principal, ev)
			}
		}
	}

	// Machine API token and configured admin principal retain full access.
	st, err := sqlite.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc := service.New(st, ledger.Nop{}, false, slog.Default())
	cfg := config.Config{AuthMode: "dev", APIToken: "machine-secret", AdminPrincipals: []string{"root"}}
	authr, err := auth.New(context.Background(), cfg, slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	h := New(cfg, svc, slog.Default(), nil, authr).Handler()
	do := func(principal, path, body string, headers map[string]string) *httptest.ResponseRecorder {
		var r *http.Request
		if body == "" {
			r = httptest.NewRequest(http.MethodGet, path, nil)
		} else {
			r = httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
			r.Header.Set("Content-Type", "application/json")
		}
		if principal != "" {
			r.Header.Set("X-Kestrel-Principal", principal)
		}
		for k, v := range headers {
			r.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		return rec
	}
	if rec := do("alice", "/api/v1/projects", `{"key":"gamma","name":"Gamma"}`, nil); rec.Code != http.StatusCreated {
		t.Fatalf("alice create gamma = %d: %s", rec.Code, rec.Body)
	}
	if rec := do("alice", "/api/v1/projects/gamma/issues", `{"title":"Private"}`, nil); rec.Code != http.StatusCreated {
		t.Fatalf("alice issue = %d: %s", rec.Code, rec.Body)
	}
	// Unrelated browser user still denied.
	if rec := do("bob", "/api/v1/projects/gamma/issues", "", nil); rec.Code != http.StatusForbidden {
		t.Fatalf("bob gamma issues = %d, want 403", rec.Code)
	}
	// Configured admin principal bypasses membership.
	if rec := do("root", "/api/v1/projects/gamma/issues", "", nil); rec.Code != http.StatusOK {
		t.Fatalf("admin gamma issues = %d: %s", rec.Code, rec.Body)
	}
	// Static machine API token bypasses membership.
	if rec := do("doctor-sentinel", "/api/v1/projects/gamma/issues", "",
		map[string]string{"Authorization": "Bearer machine-secret"}); rec.Code != http.StatusOK {
		t.Fatalf("machine gamma issues = %d: %s", rec.Code, rec.Body)
	}
	// Admin sees all projects.
	var projects []domain.Project
	if err := json.Unmarshal(do("root", "/api/v1/projects", "", nil).Body.Bytes(), &projects); err != nil {
		t.Fatal(err)
	}
	if len(projects) != 1 || projects[0].Key != "gamma" {
		t.Fatalf("admin projects = %+v", projects)
	}
}
