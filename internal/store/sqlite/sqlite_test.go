package sqlite

import (
	"context"
	"testing"
	"time"

	"github.com/radryc/kestrel/internal/domain"
	"github.com/radryc/kestrel/internal/store"
)

func newStore(t *testing.T) *Store {
	t.Helper()
	st, err := Open(":memory:")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func seedProject(t *testing.T, st *Store, key string) domain.Project {
	t.Helper()
	now := time.Now().UTC()
	p := domain.Project{ID: "prj_" + key, Key: key, Name: key, CreatedBy: "alice", CreatedAt: now, UpdatedAt: now}
	if err := st.CreateProject(context.Background(), p); err != nil {
		t.Fatalf("create project: %v", err)
	}
	return p
}

func item(project domain.Project, id string, kind domain.Kind, title string) domain.WorkItem {
	now := time.Now().UTC()
	return domain.WorkItem{
		ID: id, ProjectID: project.ID, Kind: kind, Title: title,
		State: domain.StateOpen, Priority: domain.PriorityMedium,
		Labels: []string{"backend"}, CreatedBy: "alice", CreatedAt: now, UpdatedAt: now,
	}
}

func TestCreateWorkItemAllocatesProjectWideNumbers(t *testing.T) {
	st := newStore(t)
	project := seedProject(t, st, "kes")
	ctx := context.Background()

	issue := item(project, "wi_issue", domain.KindIssue, "First")
	if err := st.CreateWorkItem(ctx, &issue); err != nil {
		t.Fatalf("create issue: %v", err)
	}
	if issue.Number != 1 || issue.Ref != "kes-1" {
		t.Fatalf("issue number/ref = %d/%q, want 1/kes-1", issue.Number, issue.Ref)
	}

	review := item(project, "wi_review", domain.KindReview, "Second")
	if err := st.CreateWorkItem(ctx, &review); err != nil {
		t.Fatalf("create review: %v", err)
	}
	if review.Number != 2 || review.Ref != "kes-2" {
		t.Fatalf("review number/ref = %d/%q, want 2/kes-2", review.Number, review.Ref)
	}

	got, err := st.GetWorkItemByRef(ctx, "kes-2")
	if err != nil {
		t.Fatalf("get by ref: %v", err)
	}
	if got.ID != "wi_review" || got.Kind != domain.KindReview {
		t.Fatalf("got %s/%s, want wi_review/review", got.ID, got.Kind)
	}
}

func TestWorkItemRelationsAndInbox(t *testing.T) {
	st := newStore(t)
	project := seedProject(t, st, "kes")
	ctx := context.Background()

	issue := item(project, "wi_issue", domain.KindIssue, "Broken deploy")
	issue.Assignee = "alice"
	issue.Priority = domain.PriorityHigh
	if err := st.CreateWorkItem(ctx, &issue); err != nil {
		t.Fatalf("create issue: %v", err)
	}

	review := item(project, "wi_review", domain.KindReview, "Rollback")
	review.ReviewKind = string(domain.ReviewDeploy)
	review.SubjectRef = "guardian://prod/payments"
	review.Risk = "high"
	if err := st.CreateWorkItem(ctx, &review); err != nil {
		t.Fatalf("create review: %v", err)
	}

	if err := st.AddComment(ctx, domain.Comment{
		ID: "cmt_1", WorkItemID: issue.ID, Author: "bob", Body: "on it",
		CreatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatalf("add comment: %v", err)
	}
	if err := st.AddLink(ctx, domain.Link{
		ID: "lnk_1", WorkItemID: issue.ID, Kind: domain.LinkTrace,
		Ref: "trace://abc123", Label: "failing trace", CreatedBy: "bob", CreatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatalf("add link: %v", err)
	}
	if err := st.AddEvent(ctx, domain.Event{
		ID: "evt_1", WorkItemID: issue.ID, Type: "issue.created", Actor: "alice", CreatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatalf("add event: %v", err)
	}
	if err := st.UpsertVote(ctx, domain.Vote{
		ReviewID: review.ID, Principal: "alice", Decision: domain.VoteApprove, CreatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatalf("vote: %v", err)
	}
	if err := st.UpsertCheck(ctx, domain.Check{
		ReviewID: review.ID, Name: "guardian/plan", Status: domain.CheckFailing,
		Detail: "drift", UpdatedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatalf("check: %v", err)
	}

	got, err := st.GetWorkItem(ctx, issue.ID)
	if err != nil {
		t.Fatalf("get issue: %v", err)
	}
	if got.CommentCount != 1 {
		t.Fatalf("comment count = %d, want 1", got.CommentCount)
	}
	comments, _ := st.ListComments(ctx, issue.ID)
	links, _ := st.ListLinks(ctx, issue.ID)
	events, _ := st.ListEvents(ctx, issue.ID, 10)
	if len(comments) != 1 || len(links) != 1 || len(events) != 1 {
		t.Fatalf("relations = %d comments, %d links, %d events", len(comments), len(links), len(events))
	}

	gotReview, err := st.GetWorkItem(ctx, review.ID)
	if err != nil {
		t.Fatalf("get review: %v", err)
	}
	if len(gotReview.Votes) != 1 || len(gotReview.Checks) != 1 {
		t.Fatalf("review votes/checks = %d/%d, want 1/1", len(gotReview.Votes), len(gotReview.Checks))
	}

	inbox, err := st.Inbox(ctx, "alice")
	if err != nil {
		t.Fatalf("inbox: %v", err)
	}
	if len(inbox.Assigned) != 1 || len(inbox.ReviewQueue) != 1 || len(inbox.FailingChecks) != 1 {
		t.Fatalf("inbox = %d assigned, %d reviews, %d failing",
			len(inbox.Assigned), len(inbox.ReviewQueue), len(inbox.FailingChecks))
	}

	list, err := st.ListWorkItems(ctx, store.WorkItemFilter{
		ProjectKey: "kes", Kind: domain.KindReview,
		ReviewKind: domain.ReviewDeploy, States: []domain.State{domain.StateOpen},
	})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(list) != 1 || list[0].ID != review.ID {
		t.Fatalf("filtered list = %+v", list)
	}
}

func TestUpdateWorkItem(t *testing.T) {
	st := newStore(t)
	project := seedProject(t, st, "kes")
	ctx := context.Background()

	it := item(project, "wi_1", domain.KindIssue, "Old")
	if err := st.CreateWorkItem(ctx, &it); err != nil {
		t.Fatalf("create: %v", err)
	}
	it.Title = "New"
	it.State = domain.StateClosed
	it.Priority = domain.PriorityUrgent
	it.UpdatedAt = time.Now().UTC()
	if err := st.UpdateWorkItem(ctx, it); err != nil {
		t.Fatalf("update: %v", err)
	}
	got, err := st.GetWorkItem(ctx, it.ID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Title != "New" || got.State != domain.StateClosed || got.Priority != domain.PriorityUrgent {
		t.Fatalf("updated item = %+v", got)
	}
}
