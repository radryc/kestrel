package service

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"

	"github.com/radryc/kestrel/internal/domain"
	"github.com/radryc/kestrel/internal/ledger"
	"github.com/radryc/kestrel/internal/store/sqlite"
)

func newService(t *testing.T) *Service {
	t.Helper()
	st, err := sqlite.Open(":memory:")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	return New(st, ledger.Nop{}, false, log)
}

func TestValidation(t *testing.T) {
	svc := newService(t)
	ctx := context.Background()

	if _, err := svc.CreateProject(ctx, "alice", domain.CreateProjectInput{Key: "X", Name: "bad"}); !errors.Is(err, ErrValidation) {
		t.Fatalf("invalid key error = %v", err)
	}
	project, err := svc.CreateProject(ctx, "alice", domain.CreateProjectInput{Key: "kes", Name: "Kestrel"})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	if _, err := svc.CreateProject(ctx, "alice", domain.CreateProjectInput{Key: "kes", Name: "dupe"}); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate project error = %v", err)
	}

	if _, err := svc.CreateIssue(ctx, "alice", project.Key, domain.CreateWorkItemInput{}); !errors.Is(err, ErrValidation) {
		t.Fatalf("empty title error = %v", err)
	}
	if _, err := svc.CreateIssue(ctx, "alice", project.Key, domain.CreateWorkItemInput{
		Title: "x", Priority: "whenever",
	}); !errors.Is(err, ErrValidation) {
		t.Fatalf("bad priority error = %v", err)
	}
	if _, err := svc.CreateReview(ctx, "alice", project.Key, domain.CreateWorkItemInput{
		Title: "x", ReviewKind: "vibes",
	}); !errors.Is(err, ErrValidation) {
		t.Fatalf("bad review kind error = %v", err)
	}
}

func TestIssueLifecycle(t *testing.T) {
	svc := newService(t)
	ctx := context.Background()
	project, _ := svc.CreateProject(ctx, "alice", domain.CreateProjectInput{Key: "kes", Name: "Kestrel"})

	issue, err := svc.CreateIssue(ctx, "alice", project.Key, domain.CreateWorkItemInput{
		Title: "Broken deploy", Priority: domain.PriorityHigh, Labels: []string{"Backend", "backend"},
	})
	if err != nil {
		t.Fatalf("create issue: %v", err)
	}
	if issue.Ref != "kes-1" || len(issue.Labels) != 1 || issue.Labels[0] != "backend" {
		t.Fatalf("issue = %+v", issue)
	}

	if _, err := svc.AddComment(ctx, "bob", issue.Ref, domain.AddCommentInput{}); !errors.Is(err, ErrValidation) {
		t.Fatalf("empty comment error = %v", err)
	}
	if _, err := svc.AddComment(ctx, "bob", issue.Ref, domain.AddCommentInput{Body: "on it"}); err != nil {
		t.Fatalf("add comment: %v", err)
	}
	if _, err := svc.AddLink(ctx, "bob", issue.Ref, domain.AddLinkInput{Kind: "trace", Ref: "trace://abc"}); err != nil {
		t.Fatalf("add link: %v", err)
	}
	if _, err := svc.AddLink(ctx, "bob", issue.Ref, domain.AddLinkInput{Kind: "nope", Ref: "x"}); !errors.Is(err, ErrValidation) {
		t.Fatalf("bad link error = %v", err)
	}

	state := domain.StateClosed
	updated, err := svc.UpdateIssue(ctx, "bob", issue.Ref, domain.UpdateWorkItemInput{State: &state})
	if err != nil {
		t.Fatalf("close issue: %v", err)
	}
	if updated.State != domain.StateClosed {
		t.Fatalf("state = %s", updated.State)
	}

	detail, err := svc.Detail(ctx, issue.Ref)
	if err != nil {
		t.Fatalf("detail: %v", err)
	}
	if len(detail.Comments) != 1 || len(detail.Links) != 1 {
		t.Fatalf("detail = %d comments, %d links", len(detail.Comments), len(detail.Links))
	}
}

func TestReviewDecision(t *testing.T) {
	svc := newService(t)
	ctx := context.Background()
	project, _ := svc.CreateProject(ctx, "alice", domain.CreateProjectInput{Key: "kes", Name: "Kestrel"})

	review, err := svc.CreateReview(ctx, "alice", project.Key, domain.CreateWorkItemInput{
		Title: "Rollback", ReviewKind: "deploy", SubjectRef: "guardian://prod/payments", Risk: "high",
	})
	if err != nil {
		t.Fatalf("create review: %v", err)
	}
	if review.Ref != "kes-1" || review.ReviewKind != "deploy" {
		t.Fatalf("review = %+v", review)
	}

	if _, err := svc.UpsertCheck(ctx, "ci", review.Ref, domain.UpsertCheckInput{Name: "plan", Status: "failing"}); err != nil {
		t.Fatalf("check: %v", err)
	}
	if _, err := svc.UpsertCheck(ctx, "ci", review.Ref, domain.UpsertCheckInput{Name: "plan", Status: "nope"}); !errors.Is(err, ErrValidation) {
		t.Fatalf("bad check error = %v", err)
	}

	if _, err := svc.DecideReview(ctx, "alice", review.Ref, domain.DecisionInput{Decision: "approve", Comment: "ok"}); err != nil {
		t.Fatalf("decide: %v", err)
	}
	got, err := svc.GetWorkItem(ctx, review.Ref)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.State != domain.StateApproved || got.DecidedBy != "alice" || len(got.Votes) != 1 || len(got.Checks) != 1 {
		t.Fatalf("decided = %+v", got)
	}
	if _, err := svc.DecideReview(ctx, "bob", review.Ref, domain.DecisionInput{Decision: "reject"}); !errors.Is(err, ErrConflict) {
		t.Fatalf("second decision error = %v", err)
	}

	issue, _ := svc.CreateIssue(ctx, "alice", project.Key, domain.CreateWorkItemInput{Title: "an issue"})
	if _, err := svc.DecideReview(ctx, "alice", issue.Ref, domain.DecisionInput{Decision: "approve"}); !errors.Is(err, ErrValidation) {
		t.Fatalf("decide issue error = %v", err)
	}
}
