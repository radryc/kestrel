package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/radryc/kestrel/internal/domain"
	"github.com/radryc/kestrel/internal/store"
)

func TestStoreReadFilterAndErrorPaths(t *testing.T) {
	st := newStore(t)
	project := seedProject(t, st, "kes")
	ctx := context.Background()

	if _, err := st.GetProject(ctx, "ghost"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing project = %v", err)
	}
	if projects, err := st.ListProjects(ctx); err != nil || len(projects) != 1 {
		t.Fatalf("projects = %v, %v", projects, err)
	}
	if err := st.CreateProject(ctx, project); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("duplicate project = %v", err)
	}

	issue := item(project, "wi_issue", domain.KindIssue, "Issue")
	issue.Assignee = "alice"
	if err := st.CreateWorkItem(ctx, &issue); err != nil {
		t.Fatalf("issue: %v", err)
	}
	second := item(project, "wi_issue2", domain.KindIssue, "Second")
	if err := st.CreateWorkItem(ctx, &second); err != nil {
		t.Fatalf("second: %v", err)
	}
	review := item(project, "wi_review", domain.KindReview, "Review")
	review.ReviewKind = string(domain.ReviewDeploy)
	if err := st.CreateWorkItem(ctx, &review); err != nil {
		t.Fatalf("review: %v", err)
	}

	if got, err := st.GetWorkItemByRef(ctx, issue.ID); err != nil || got.ID != issue.ID {
		t.Fatalf("by id = %+v, %v", got, err)
	}
	if _, err := st.GetWorkItem(ctx, "ghost"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("missing item = %v", err)
	}

	cases := []struct {
		name   string
		filter store.WorkItemFilter
		want   int
	}{
		{"project", store.WorkItemFilter{ProjectKey: "kes"}, 3},
		{"kind", store.WorkItemFilter{Kind: domain.KindIssue}, 2},
		{"state", store.WorkItemFilter{States: []domain.State{domain.StateOpen}}, 3},
		{"assignee", store.WorkItemFilter{Assignee: "alice"}, 1},
		{"review-kind", store.WorkItemFilter{ReviewKind: domain.ReviewDeploy}, 1},
		{"limit", store.WorkItemFilter{Limit: 1}, 1},
		{"no-match", store.WorkItemFilter{ProjectKey: "other"}, 0},
	}
	for _, tc := range cases {
		got, err := st.ListWorkItems(ctx, tc.filter)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if len(got) != tc.want {
			t.Errorf("%s = %d, want %d", tc.name, len(got), tc.want)
		}
	}

	missing := item(project, "wi_missing", domain.KindIssue, "Missing")
	missing.ProjectID = "prj_ghost"
	if err := st.CreateWorkItem(ctx, &missing); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("ghost project item = %v", err)
	}

	ghostUpdate := item(project, "wi_ghost", domain.KindIssue, "Ghost")
	if err := st.UpdateWorkItem(ctx, ghostUpdate); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("ghost update = %v", err)
	}
	if err := st.AddComment(ctx, domain.Comment{ID: "c", WorkItemID: "ghost", Author: "a", Body: "b", CreatedAt: time.Now()}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("ghost comment = %v", err)
	}
	if err := st.AddLink(ctx, domain.Link{ID: "l", WorkItemID: "ghost", Kind: "trace", Ref: "x", CreatedBy: "a", CreatedAt: time.Now()}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("ghost link = %v", err)
	}
	if err := st.UpsertVote(ctx, domain.Vote{ReviewID: "ghost", Principal: "a", Decision: "approve", CreatedAt: time.Now()}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("ghost vote = %v", err)
	}
	if err := st.UpsertCheck(ctx, domain.Check{ReviewID: "ghost", Name: "x", Status: "passing", UpdatedAt: time.Now()}); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("ghost check = %v", err)
	}
}

func TestStoreInboxEmptyAndEvents(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()

	inbox, err := st.Inbox(ctx, "alice")
	if err != nil {
		t.Fatalf("inbox: %v", err)
	}
	if inbox.Assigned == nil || inbox.ReviewQueue == nil || inbox.FailingChecks == nil || inbox.RecentActivity == nil {
		t.Fatalf("inbox arrays must not be nil: %+v", inbox)
	}

	if err := st.AddEvent(ctx, domain.Event{ID: "evt", WorkItemID: "wi", Type: "test", Actor: "alice", CreatedAt: time.Now()}); err != nil {
		t.Fatalf("event: %v", err)
	}
	events, err := st.ListEvents(ctx, "wi", 0)
	if err != nil || len(events) != 1 || string(events[0].Payload) != "{}" {
		t.Fatalf("events = %+v, %v", events, err)
	}
	recent, err := st.RecentEvents(ctx, 0)
	if err != nil || len(recent) != 1 {
		t.Fatalf("recent = %+v, %v", recent, err)
	}
}

func TestStoreFilePersistenceAndBadPath(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "kestrel.db")
	st, err := Open(path)
	if err != nil {
		t.Fatalf("open file: %v", err)
	}
	project := seedProject(t, st, "kes")
	if err := st.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	st, err = Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer st.Close()
	projects, err := st.ListProjects(context.Background())
	if err != nil || len(projects) != 1 || projects[0].Key != project.Key {
		t.Fatalf("projects = %+v, %v", projects, err)
	}

	if _, err := Open(filepath.Join(dir, "missing", "kestrel.db")); err == nil {
		t.Fatal("missing parent directory should fail")
	}
}

func TestScanAndTimeHelpers(t *testing.T) {
	if !tparse("not-a-time").IsZero() {
		t.Fatal("invalid time should be zero")
	}
	if nullTime(nil) != nil {
		t.Fatal("nil time should be nil")
	}
	now := time.Now().UTC()
	if nullTime(&now) == nil {
		t.Fatal("time should encode")
	}
	if got := parseNullTime(sql.NullString{Valid: true, String: "bad"}); got == nil {
		t.Fatal("valid null string should return a pointer")
	}
	if got := parseNullTime(sql.NullString{}); got != nil {
		t.Fatal("invalid null string should be nil")
	}
	if !isConstraint(errors.New("UNIQUE constraint failed: x")) || isConstraint(nil) {
		t.Fatal("isConstraint")
	}
	if !isFK(errors.New("FOREIGN KEY constraint failed")) || isFK(nil) {
		t.Fatal("isFK")
	}
}

func TestBadLabelsFallBackToEmpty(t *testing.T) {
	st := newStore(t)
	project := seedProject(t, st, "kes")
	ctx := context.Background()
	it := item(project, "wi_bad", domain.KindIssue, "Bad labels")
	if err := st.CreateWorkItem(ctx, &it); err != nil {
		t.Fatal(err)
	}
	if _, err := st.db.ExecContext(ctx, `UPDATE work_items SET labels = 'not-json' WHERE id = ?`, it.ID); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetWorkItem(ctx, it.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Labels == nil || len(got.Labels) != 0 {
		t.Fatalf("labels = %v", got.Labels)
	}
	if _, err := st.db.ExecContext(ctx, `UPDATE work_items SET labels = 'null' WHERE id = ?`, it.ID); err != nil {
		t.Fatal(err)
	}
	got, err = st.GetWorkItem(ctx, it.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Labels == nil {
		t.Fatal("labels should be empty, not nil")
	}
}

func TestUpsertUpdatesAndListDefaults(t *testing.T) {
	st := newStore(t)
	project := seedProject(t, st, "kes")
	ctx := context.Background()
	review := item(project, "wi_review", domain.KindReview, "Review")
	if err := st.CreateWorkItem(ctx, &review); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertVote(ctx, domain.Vote{ReviewID: review.ID, Principal: "alice", Decision: "approve", Comment: "first", CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(time.Minute)
	if err := st.UpsertVote(ctx, domain.Vote{ReviewID: review.ID, Principal: "alice", Decision: "reject", Comment: "changed", CreatedAt: later}); err != nil {
		t.Fatal(err)
	}
	votes, err := st.ListVotes(ctx, review.ID)
	if err != nil || len(votes) != 1 || votes[0].Decision != domain.VoteReject || votes[0].Comment != "changed" {
		t.Fatalf("votes = %+v, %v", votes, err)
	}

	if err := st.UpsertCheck(ctx, domain.Check{ReviewID: review.ID, Name: "plan", Status: "pending", UpdatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertCheck(ctx, domain.Check{ReviewID: review.ID, Name: "plan", Status: "passing", Detail: "ok", UpdatedAt: later}); err != nil {
		t.Fatal(err)
	}
	checks, err := st.ListChecks(ctx, review.ID)
	if err != nil || len(checks) != 1 || checks[0].Status != domain.CheckPassing || checks[0].Detail != "ok" {
		t.Fatalf("checks = %+v, %v", checks, err)
	}
	if strings.TrimSpace(checks[0].Name) != "plan" {
		t.Fatalf("check name = %q", checks[0].Name)
	}
}

func TestClosedStoreErrors(t *testing.T) {
	st, err := Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	now := time.Now()
	project := domain.Project{ID: "p", Key: "kes", Name: "Kestrel", CreatedBy: "a", CreatedAt: now, UpdatedAt: now}
	item := domain.WorkItem{ID: "w", ProjectID: "p", Kind: domain.KindIssue, Title: "x", State: domain.StateOpen, Priority: domain.PriorityMedium, CreatedBy: "a", CreatedAt: now, UpdatedAt: now}

	assertErr := func(name string, err error) {
		if err == nil {
			t.Errorf("%s should fail on a closed store", name)
		}
	}

	assertErr("create project", st.CreateProject(ctx, project))
	_, err = st.GetProject(ctx, "kes")
	assertErr("get project", err)
	_, err = st.ListProjects(ctx)
	assertErr("list projects", err)
	assertErr("create item", st.CreateWorkItem(ctx, &item))
	_, err = st.GetWorkItem(ctx, "w")
	assertErr("get item", err)
	_, err = st.GetWorkItemByRef(ctx, "w")
	assertErr("get item by ref", err)
	_, err = st.ListWorkItems(ctx, store.WorkItemFilter{})
	assertErr("list items", err)
	assertErr("update item", st.UpdateWorkItem(ctx, item))
	assertErr("add comment", st.AddComment(ctx, domain.Comment{ID: "c", WorkItemID: "w", Author: "a", Body: "b", CreatedAt: now}))
	_, err = st.ListComments(ctx, "w")
	assertErr("list comments", err)
	assertErr("add link", st.AddLink(ctx, domain.Link{ID: "l", WorkItemID: "w", Kind: "trace", Ref: "x", CreatedBy: "a", CreatedAt: now}))
	_, err = st.ListLinks(ctx, "w")
	assertErr("list links", err)
	assertErr("add event", st.AddEvent(ctx, domain.Event{ID: "e", WorkItemID: "w", Type: "x", Actor: "a", CreatedAt: now}))
	_, err = st.ListEvents(ctx, "w", 1)
	assertErr("list events", err)
	_, err = st.RecentEvents(ctx, 1)
	assertErr("recent events", err)
	assertErr("upsert vote", st.UpsertVote(ctx, domain.Vote{ReviewID: "w", Principal: "a", Decision: "approve", CreatedAt: now}))
	_, err = st.ListVotes(ctx, "w")
	assertErr("list votes", err)
	assertErr("upsert check", st.UpsertCheck(ctx, domain.Check{ReviewID: "w", Name: "x", Status: "passing", UpdatedAt: now}))
	_, err = st.ListChecks(ctx, "w")
	assertErr("list checks", err)
	_, err = st.Inbox(ctx, "a")
	assertErr("inbox", err)
}

func TestEventWithPayload(t *testing.T) {
	st := newStore(t)
	ctx := context.Background()
	if err := st.AddEvent(ctx, domain.Event{
		ID: "evt", WorkItemID: "wi", Type: "test", Actor: "alice",
		Payload: []byte(`{"k":"v"}`), CreatedAt: time.Now(),
	}); err != nil {
		t.Fatal(err)
	}
	events, err := st.ListEvents(ctx, "wi", 10)
	if err != nil || len(events) != 1 || string(events[0].Payload) != `{"k":"v"}` {
		t.Fatalf("events = %+v, %v", events, err)
	}
}
