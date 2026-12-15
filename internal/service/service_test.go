package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/radryc/kestrel/internal/domain"
	"github.com/radryc/kestrel/internal/ledger"
	"github.com/radryc/kestrel/internal/store"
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

func TestServiceReadPathsAndLists(t *testing.T) {
	svc := newService(t)
	ctx := context.Background()

	project, err := svc.CreateProject(ctx, "alice", domain.CreateProjectInput{Key: "kes", Name: "Kestrel"})
	if err != nil {
		t.Fatalf("project: %v", err)
	}
	if projects, err := svc.ListProjects(ctx); err != nil || len(projects) != 1 {
		t.Fatalf("projects = %v, %v", projects, err)
	}
	if got, err := svc.GetProject(ctx, "KES"); err != nil || got.ID != project.ID {
		t.Fatalf("get project = %+v, %v", got, err)
	}

	issue, err := svc.CreateIssue(ctx, "alice", project.Key, domain.CreateWorkItemInput{Title: "Issue"})
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	review, err := svc.CreateReview(ctx, "alice", project.Key, domain.CreateWorkItemInput{
		Title: "Review", ReviewKind: "code",
	})
	if err != nil {
		t.Fatalf("review: %v", err)
	}
	if items, err := svc.ListIssues(ctx, store.WorkItemFilter{ProjectKey: project.Key}); err != nil || len(items) != 1 {
		t.Fatalf("issues = %v, %v", items, err)
	}
	if items, err := svc.ListReviews(ctx, store.WorkItemFilter{ProjectKey: project.Key}); err != nil || len(items) != 1 {
		t.Fatalf("reviews = %v, %v", items, err)
	}
	if items, err := svc.ListIssues(ctx, store.WorkItemFilter{Assignee: "nobody"}); err != nil || len(items) != 0 {
		t.Fatalf("filtered issues = %v, %v", items, err)
	}

	if _, err := svc.AddComment(ctx, "bob", issue.Ref, domain.AddCommentInput{Body: "hello"}); err != nil {
		t.Fatalf("comment: %v", err)
	}
	if comments, err := svc.ListComments(ctx, issue.Ref); err != nil || len(comments) != 1 {
		t.Fatalf("comments = %v, %v", comments, err)
	}
	if _, err := svc.AddLink(ctx, "bob", issue.Ref, domain.AddLinkInput{Kind: "trace", Ref: "trace://1"}); err != nil {
		t.Fatalf("link: %v", err)
	}
	if links, err := svc.ListLinks(ctx, issue.Ref); err != nil || len(links) != 1 {
		t.Fatalf("links = %v, %v", links, err)
	}
	if events, err := svc.ListEvents(ctx, issue.Ref); err != nil || len(events) < 3 {
		t.Fatalf("events = %d, %v", len(events), err)
	}
	if _, err := svc.UpsertCheck(ctx, "ci", review.Ref, domain.UpsertCheckInput{Name: "plan", Status: "passing"}); err != nil {
		t.Fatalf("check: %v", err)
	}
	if checks, err := svc.ListChecks(ctx, review.Ref); err != nil || len(checks) != 1 {
		t.Fatalf("checks = %v, %v", checks, err)
	}
	if _, err := svc.DecideReview(ctx, "alice", review.Ref, domain.DecisionInput{Decision: "approve"}); err != nil {
		t.Fatalf("decision: %v", err)
	}
	if votes, err := svc.ListVotes(ctx, review.Ref); err != nil || len(votes) != 1 {
		t.Fatalf("votes = %v, %v", votes, err)
	}
	if inbox, err := svc.Inbox(ctx, "alice"); err != nil || len(inbox.Assigned) != 0 {
		t.Fatalf("inbox = %+v, %v", inbox, err)
	}
	if events, err := svc.RecentEvents(ctx, 5); err != nil || len(events) == 0 {
		t.Fatalf("recent = %d, %v", len(events), err)
	}
}

func TestIssueUpdateValidation(t *testing.T) {
	svc := newService(t)
	ctx := context.Background()
	project, _ := svc.CreateProject(ctx, "alice", domain.CreateProjectInput{Key: "kes", Name: "Kestrel"})
	issue, _ := svc.CreateIssue(ctx, "alice", project.Key, domain.CreateWorkItemInput{Title: "Old"})

	title, body, assignee := "New", "body", "bob"
	state, priority := domain.StateClosed, domain.PriorityUrgent
	labels := []string{"Ops", "ops", ""}
	updated, err := svc.UpdateIssue(ctx, "alice", issue.Ref, domain.UpdateWorkItemInput{
		Title: &title, Body: &body, Assignee: &assignee, State: &state, Priority: &priority, Labels: &labels,
	})
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if updated.Title != "New" || updated.State != domain.StateClosed || updated.Priority != domain.PriorityUrgent ||
		updated.Assignee != "bob" || len(updated.Labels) != 1 {
		t.Fatalf("updated = %+v", updated)
	}

	empty := ""
	if _, err := svc.UpdateIssue(ctx, "alice", issue.Ref, domain.UpdateWorkItemInput{Title: &empty}); !errors.Is(err, ErrValidation) {
		t.Fatalf("empty title = %v", err)
	}
	badState := domain.StateApproved
	if _, err := svc.UpdateIssue(ctx, "alice", issue.Ref, domain.UpdateWorkItemInput{State: &badState}); !errors.Is(err, ErrValidation) {
		t.Fatalf("bad issue state = %v", err)
	}
	badPriority := domain.Priority("whenever")
	if _, err := svc.UpdateIssue(ctx, "alice", issue.Ref, domain.UpdateWorkItemInput{Priority: &badPriority}); !errors.Is(err, ErrValidation) {
		t.Fatalf("bad priority = %v", err)
	}
	if got, err := svc.UpdateIssue(ctx, "alice", issue.Ref, domain.UpdateWorkItemInput{}); err != nil || got.ID != issue.ID {
		t.Fatalf("no-op update = %+v, %v", got, err)
	}
}

func TestReviewUpdateValidation(t *testing.T) {
	svc := newService(t)
	ctx := context.Background()
	project, _ := svc.CreateProject(ctx, "alice", domain.CreateProjectInput{Key: "kes", Name: "Kestrel"})
	review, _ := svc.CreateReview(ctx, "alice", project.Key, domain.CreateWorkItemInput{Title: "Review", ReviewKind: "deploy"})

	state := domain.StateMerged
	priority := domain.PriorityHigh
	updated, err := svc.UpdateReview(ctx, "bob", review.Ref, domain.UpdateWorkItemInput{State: &state, Priority: &priority})
	if err != nil {
		t.Fatalf("update review: %v", err)
	}
	if updated.State != domain.StateMerged || updated.Priority != domain.PriorityHigh {
		t.Fatalf("updated = %+v", updated)
	}
	bad := domain.StateClosed
	if _, err := svc.UpdateReview(ctx, "bob", review.Ref, domain.UpdateWorkItemInput{State: &bad}); !errors.Is(err, ErrValidation) {
		t.Fatalf("bad review state = %v", err)
	}
	if _, err := svc.UpdateIssue(ctx, "bob", review.Ref, domain.UpdateWorkItemInput{}); !errors.Is(err, ErrValidation) {
		t.Fatalf("issue update on review = %v", err)
	}
}

func TestCommentLinkAndDecisionValidation(t *testing.T) {
	svc := newService(t)
	ctx := context.Background()
	project, _ := svc.CreateProject(ctx, "alice", domain.CreateProjectInput{Key: "kes", Name: "Kestrel"})
	issue, _ := svc.CreateIssue(ctx, "alice", project.Key, domain.CreateWorkItemInput{Title: "Issue"})
	review, _ := svc.CreateReview(ctx, "alice", project.Key, domain.CreateWorkItemInput{Title: "Review", ReviewKind: "incident"})

	if _, err := svc.AddComment(ctx, "bob", issue.Ref, domain.AddCommentInput{Body: strings.Repeat("x", 64*1024+1)}); !errors.Is(err, ErrValidation) {
		t.Fatalf("large comment = %v", err)
	}
	if _, err := svc.AddLink(ctx, "bob", issue.Ref, domain.AddLinkInput{Kind: "trace"}); !errors.Is(err, ErrValidation) {
		t.Fatalf("missing ref = %v", err)
	}
	if _, err := svc.AddLink(ctx, "bob", issue.Ref, domain.AddLinkInput{Kind: "trace", Ref: strings.Repeat("x", 2049)}); !errors.Is(err, ErrValidation) {
		t.Fatalf("long ref = %v", err)
	}
	if _, err := svc.AddLink(ctx, "bob", issue.Ref, domain.AddLinkInput{Kind: "trace", Ref: "x", Label: strings.Repeat("x", 201)}); !errors.Is(err, ErrValidation) {
		t.Fatalf("long label = %v", err)
	}

	if _, err := svc.DecideReview(ctx, "alice", review.Ref, domain.DecisionInput{Decision: "maybe"}); !errors.Is(err, ErrValidation) {
		t.Fatalf("bad decision = %v", err)
	}
	if _, err := svc.DecideReview(ctx, "alice", review.Ref, domain.DecisionInput{
		Decision: "approve", Comment: strings.Repeat("x", 16*1024+1),
	}); !errors.Is(err, ErrValidation) {
		t.Fatalf("long decision comment = %v", err)
	}
	got, err := svc.DecideReview(ctx, "alice", review.Ref, domain.DecisionInput{Decision: "request_changes"})
	if err != nil {
		t.Fatalf("request changes: %v", err)
	}
	if got.State != domain.StateOpen || got.Decision != "request_changes" {
		t.Fatalf("request changes = %+v", got)
	}
	got, err = svc.DecideReview(ctx, "bob", review.Ref, domain.DecisionInput{Decision: "reject"})
	if err != nil || got.State != domain.StateRejected {
		t.Fatalf("reject = %+v, %v", got, err)
	}
}

func TestCheckValidation(t *testing.T) {
	svc := newService(t)
	ctx := context.Background()
	project, _ := svc.CreateProject(ctx, "alice", domain.CreateProjectInput{Key: "kes", Name: "Kestrel"})
	review, _ := svc.CreateReview(ctx, "alice", project.Key, domain.CreateWorkItemInput{Title: "Review", ReviewKind: "design"})
	issue, _ := svc.CreateIssue(ctx, "alice", project.Key, domain.CreateWorkItemInput{Title: "Issue"})

	if _, err := svc.UpsertCheck(ctx, "ci", review.Ref, domain.UpsertCheckInput{Name: "", Status: "passing"}); !errors.Is(err, ErrValidation) {
		t.Fatalf("empty name = %v", err)
	}
	if _, err := svc.UpsertCheck(ctx, "ci", review.Ref, domain.UpsertCheckInput{Name: strings.Repeat("x", 201), Status: "passing"}); !errors.Is(err, ErrValidation) {
		t.Fatalf("long name = %v", err)
	}
	if _, err := svc.UpsertCheck(ctx, "ci", review.Ref, domain.UpsertCheckInput{Name: "plan", Status: "nope"}); !errors.Is(err, ErrValidation) {
		t.Fatalf("bad status = %v", err)
	}
	if _, err := svc.UpsertCheck(ctx, "ci", issue.Ref, domain.UpsertCheckInput{Name: "plan", Status: "passing"}); !errors.Is(err, ErrValidation) {
		t.Fatalf("check on issue = %v", err)
	}
}

type failingLedger struct{}

func (failingLedger) Append(context.Context, domain.Event) error { return errors.New("append down") }
func (failingLedger) MirrorWorkItem(context.Context, domain.Project, domain.WorkItem, []domain.Comment, []domain.Link) error {
	return errors.New("mirror down")
}
func (failingLedger) Close() error { return nil }

func TestLedgerFailureModes(t *testing.T) {
	st, err := sqlite.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))

	bestEffort := New(st, failingLedger{}, false, log)
	project, err := bestEffort.CreateProject(context.Background(), "alice", domain.CreateProjectInput{Key: "kes", Name: "Kestrel"})
	if err != nil {
		t.Fatalf("best effort project: %v", err)
	}
	if _, err := bestEffort.CreateIssue(context.Background(), "alice", project.Key, domain.CreateWorkItemInput{Title: "Issue"}); err != nil {
		t.Fatalf("best effort issue: %v", err)
	}

	strict := New(st, failingLedger{}, true, log)
	if _, err := strict.CreateIssue(context.Background(), "alice", project.Key, domain.CreateWorkItemInput{Title: "Strict"}); err == nil {
		t.Fatal("strict ledger should fail")
	}
}

func TestNormalizeLabelsAndNewID(t *testing.T) {
	labels := normalizeLabels([]string{" A ", "a", "", strings.Repeat("x", 60)})
	if len(labels) != 2 || labels[0] != "a" {
		t.Fatalf("labels = %v", labels)
	}
	many := make([]string, 30)
	for i := range many {
		many[i] = fmt.Sprintf("l%d", i)
	}
	if got := normalizeLabels(many); len(got) != 20 {
		t.Fatalf("max labels = %d", len(got))
	}
	id := NewID("wi")
	if !strings.HasPrefix(id, "wi_") || len(id) < 20 {
		t.Fatalf("id = %q", id)
	}
}

var errBoom = errors.New("boom")

type failCreateProject struct{ store.Store }

func (f failCreateProject) CreateProject(context.Context, domain.Project) error { return errBoom }

type failListProjects struct{ store.Store }

func (f failListProjects) ListProjects(context.Context) ([]domain.Project, error) {
	return nil, errBoom
}

type failGetProject struct{ store.Store }

func (f failGetProject) GetProject(context.Context, string) (domain.Project, error) {
	return domain.Project{}, errBoom
}

type failCreateWorkItem struct{ store.Store }

func (f failCreateWorkItem) CreateWorkItem(context.Context, *domain.WorkItem) error { return errBoom }

type failGetWorkItem struct{ store.Store }

func (f failGetWorkItem) GetWorkItemByRef(context.Context, string) (domain.WorkItem, error) {
	return domain.WorkItem{}, errBoom
}

type failListWorkItems struct{ store.Store }

func (f failListWorkItems) ListWorkItems(context.Context, store.WorkItemFilter) ([]domain.WorkItem, error) {
	return nil, errBoom
}

type failUpdateWorkItem struct{ store.Store }

func (f failUpdateWorkItem) UpdateWorkItem(context.Context, domain.WorkItem) error { return errBoom }

type failAddComment struct{ store.Store }

func (f failAddComment) AddComment(context.Context, domain.Comment) error { return errBoom }

type failListComments struct{ store.Store }

func (f failListComments) ListComments(context.Context, string) ([]domain.Comment, error) {
	return nil, errBoom
}

type failAddLink struct{ store.Store }

func (f failAddLink) AddLink(context.Context, domain.Link) error { return errBoom }

type failListLinks struct{ store.Store }

func (f failListLinks) ListLinks(context.Context, string) ([]domain.Link, error) { return nil, errBoom }

type failAddEvent struct{ store.Store }

func (f failAddEvent) AddEvent(context.Context, domain.Event) error { return errBoom }

type failListEvents struct{ store.Store }

func (f failListEvents) ListEvents(context.Context, string, int) ([]domain.Event, error) {
	return nil, errBoom
}

type failRecentEvents struct{ store.Store }

func (f failRecentEvents) RecentEvents(context.Context, int) ([]domain.Event, error) {
	return nil, errBoom
}

type failUpsertVote struct{ store.Store }

func (f failUpsertVote) UpsertVote(context.Context, domain.Vote) error { return errBoom }

type failListVotes struct{ store.Store }

func (f failListVotes) ListVotes(context.Context, string) ([]domain.Vote, error) { return nil, errBoom }

type failUpsertCheck struct{ store.Store }

func (f failUpsertCheck) UpsertCheck(context.Context, domain.Check) error { return errBoom }

type failListChecks struct{ store.Store }

func (f failListChecks) ListChecks(context.Context, string) ([]domain.Check, error) {
	return nil, errBoom
}

type failInbox struct{ store.Store }

func (f failInbox) Inbox(context.Context, string) (domain.Inbox, error) {
	return domain.Inbox{}, errBoom
}

func TestServiceStoreErrors(t *testing.T) {
	ctx := context.Background()
	st, err := sqlite.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	base := New(st, ledger.Nop{}, false, log)
	project, err := base.CreateProject(ctx, "alice", domain.CreateProjectInput{Key: "kes", Name: "Kestrel"})
	if err != nil {
		t.Fatal(err)
	}
	issue, err := base.CreateIssue(ctx, "alice", project.Key, domain.CreateWorkItemInput{Title: "Issue"})
	if err != nil {
		t.Fatal(err)
	}
	review, err := base.CreateReview(ctx, "alice", project.Key, domain.CreateWorkItemInput{Title: "Review", ReviewKind: "code"})
	if err != nil {
		t.Fatal(err)
	}

	checks := []struct {
		name string
		run  func(*Service) error
	}{
		{"create-project", func(s *Service) error {
			_, err := s.CreateProject(ctx, "alice", domain.CreateProjectInput{Key: "two", Name: "Two"})
			return err
		}},
		{"list-projects", func(s *Service) error { _, err := s.ListProjects(ctx); return err }},
		{"get-project", func(s *Service) error { _, err := s.GetProject(ctx, "kes"); return err }},
		{"create-issue-get-project", func(s *Service) error {
			_, err := s.CreateIssue(ctx, "alice", "kes", domain.CreateWorkItemInput{Title: "x"})
			return err
		}},
		{"create-review-get-project", func(s *Service) error {
			_, err := s.CreateReview(ctx, "alice", "kes", domain.CreateWorkItemInput{Title: "x", ReviewKind: "code"})
			return err
		}},
		{"create-issue-create", func(s *Service) error {
			_, err := s.CreateIssue(ctx, "alice", project.Key, domain.CreateWorkItemInput{Title: "x"})
			return err
		}},
		{"create-review-create", func(s *Service) error {
			_, err := s.CreateReview(ctx, "alice", project.Key, domain.CreateWorkItemInput{Title: "x", ReviewKind: "code"})
			return err
		}},
		{"get-item", func(s *Service) error { _, err := s.GetWorkItem(ctx, issue.Ref); return err }},
		{"detail-get", func(s *Service) error { _, err := s.Detail(ctx, issue.Ref); return err }},
		{"detail-comments", func(s *Service) error { _, err := s.Detail(ctx, issue.Ref); return err }},
		{"detail-links", func(s *Service) error { _, err := s.Detail(ctx, issue.Ref); return err }},
		{"detail-events", func(s *Service) error { _, err := s.Detail(ctx, issue.Ref); return err }},
		{"list-issues", func(s *Service) error { _, err := s.ListIssues(ctx, store.WorkItemFilter{}); return err }},
		{"list-reviews", func(s *Service) error { _, err := s.ListReviews(ctx, store.WorkItemFilter{}); return err }},
		{"update-issue-get", func(s *Service) error {
			_, err := s.UpdateIssue(ctx, "alice", issue.Ref, domain.UpdateWorkItemInput{})
			return err
		}},
		{"update-issue-store", func(s *Service) error {
			title := "new"
			_, err := s.UpdateIssue(ctx, "alice", issue.Ref, domain.UpdateWorkItemInput{Title: &title})
			return err
		}},
		{"update-review-store", func(s *Service) error {
			title := "new"
			_, err := s.UpdateReview(ctx, "alice", review.Ref, domain.UpdateWorkItemInput{Title: &title})
			return err
		}},
		{"add-comment-get", func(s *Service) error {
			_, err := s.AddComment(ctx, "bob", issue.Ref, domain.AddCommentInput{Body: "x"})
			return err
		}},
		{"add-comment-store", func(s *Service) error {
			_, err := s.AddComment(ctx, "bob", issue.Ref, domain.AddCommentInput{Body: "x"})
			return err
		}},
		{"add-link-get", func(s *Service) error {
			_, err := s.AddLink(ctx, "bob", issue.Ref, domain.AddLinkInput{Kind: "trace", Ref: "x"})
			return err
		}},
		{"add-link-store", func(s *Service) error {
			_, err := s.AddLink(ctx, "bob", issue.Ref, domain.AddLinkInput{Kind: "trace", Ref: "x"})
			return err
		}},
		{"list-comments-get", func(s *Service) error { _, err := s.ListComments(ctx, issue.Ref); return err }},
		{"list-comments-store", func(s *Service) error { _, err := s.ListComments(ctx, issue.Ref); return err }},
		{"list-links-get", func(s *Service) error { _, err := s.ListLinks(ctx, issue.Ref); return err }},
		{"list-links-store", func(s *Service) error { _, err := s.ListLinks(ctx, issue.Ref); return err }},
		{"list-events-get", func(s *Service) error { _, err := s.ListEvents(ctx, issue.Ref); return err }},
		{"list-events-store", func(s *Service) error { _, err := s.ListEvents(ctx, issue.Ref); return err }},
		{"decide-get", func(s *Service) error {
			_, err := s.DecideReview(ctx, "alice", review.Ref, domain.DecisionInput{Decision: "approve"})
			return err
		}},
		{"decide-vote", func(s *Service) error {
			_, err := s.DecideReview(ctx, "alice", review.Ref, domain.DecisionInput{Decision: "approve"})
			return err
		}},
		{"decide-store", func(s *Service) error {
			_, err := s.DecideReview(ctx, "alice", review.Ref, domain.DecisionInput{Decision: "approve"})
			return err
		}},
		{"checks-get", func(s *Service) error { _, err := s.ListChecks(ctx, review.Ref); return err }},
		{"checks-store", func(s *Service) error { _, err := s.ListChecks(ctx, review.Ref); return err }},
		{"upsert-check-get", func(s *Service) error {
			_, err := s.UpsertCheck(ctx, "ci", review.Ref, domain.UpsertCheckInput{Name: "plan", Status: "passing"})
			return err
		}},
		{"upsert-check-store", func(s *Service) error {
			_, err := s.UpsertCheck(ctx, "ci", review.Ref, domain.UpsertCheckInput{Name: "plan", Status: "passing"})
			return err
		}},
		{"votes-get", func(s *Service) error { _, err := s.ListVotes(ctx, review.Ref); return err }},
		{"votes-store", func(s *Service) error { _, err := s.ListVotes(ctx, review.Ref); return err }},
		{"inbox", func(s *Service) error { _, err := s.Inbox(ctx, "alice"); return err }},
		{"recent-events", func(s *Service) error { _, err := s.RecentEvents(ctx, 5); return err }},
	}

	for _, tc := range checks {
		var wrapped store.Store
		switch tc.name {
		case "create-project":
			wrapped = failCreateProject{st}
		case "list-projects":
			wrapped = failListProjects{st}
		case "get-project", "create-issue-get-project", "create-review-get-project":
			wrapped = failGetProject{st}
		case "create-issue-create", "create-review-create":
			wrapped = failCreateWorkItem{st}
		case "get-item", "detail-get", "detail-comments", "detail-links", "detail-events",
			"update-issue-get", "add-comment-get", "add-link-get", "list-comments-get",
			"list-links-get", "list-events-get", "decide-get", "checks-get", "votes-get",
			"upsert-check-get":
			if tc.name == "detail-comments" || tc.name == "add-comment-get" || tc.name == "list-comments-get" {
				wrapped = failGetWorkItem{st}
			} else if tc.name == "detail-links" || tc.name == "add-link-get" || tc.name == "list-links-get" {
				wrapped = failGetWorkItem{st}
			} else if tc.name == "detail-events" || tc.name == "list-events-get" {
				wrapped = failGetWorkItem{st}
			} else if tc.name == "decide-get" || tc.name == "checks-get" || tc.name == "votes-get" || tc.name == "upsert-check-get" {
				wrapped = failGetWorkItem{st}
			} else if tc.name == "update-issue-get" {
				wrapped = failGetWorkItem{st}
			} else {
				wrapped = failGetWorkItem{st}
			}
		case "detail-comments-store", "list-comments-store":
			wrapped = failListComments{st}
		case "detail-links-store", "list-links-store":
			wrapped = failListLinks{st}
		case "detail-events-store", "list-events-store":
			wrapped = failListEvents{st}
		case "list-issues", "list-reviews":
			wrapped = failListWorkItems{st}
		case "update-issue-store", "update-review-store":
			wrapped = failUpdateWorkItem{st}
		case "add-comment-store":
			wrapped = failAddComment{st}
		case "add-link-store":
			wrapped = failAddLink{st}
		case "decide-vote":
			wrapped = failUpsertVote{st}
		case "decide-store":
			wrapped = failUpdateWorkItem{st}
		case "checks-store":
			wrapped = failListChecks{st}
		case "upsert-check-store":
			wrapped = failUpsertCheck{st}
		case "votes-store":
			wrapped = failListVotes{st}
		case "inbox":
			wrapped = failInbox{st}
		case "recent-events":
			wrapped = failRecentEvents{st}
		}
		if wrapped == nil {
			t.Fatalf("%s: no wrapper", tc.name)
		}
		svc := New(wrapped, ledger.Nop{}, false, log)
		if err := tc.run(svc); !errors.Is(err, errBoom) {
			t.Fatalf("%s = %v, want errBoom", tc.name, err)
		}
	}
}

func TestRecordErrors(t *testing.T) {
	ctx := context.Background()
	st, err := sqlite.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	base := New(st, ledger.Nop{}, false, log)
	project, _ := base.CreateProject(ctx, "alice", domain.CreateProjectInput{Key: "kes", Name: "Kestrel"})

	svc := New(failAddEvent{st}, ledger.Nop{}, false, log)
	if _, err := svc.CreateIssue(ctx, "alice", project.Key, domain.CreateWorkItemInput{Title: "x"}); !errors.Is(err, errBoom) {
		t.Fatalf("create issue event = %v", err)
	}
}

func TestNewDefaults(t *testing.T) {
	svc := New(nil, nil, false, nil)
	if svc.ledger == nil || svc.log == nil {
		t.Fatal("defaults not applied")
	}
}

type fakeOnCall struct {
	info  domain.OnCallInfo
	err   error
	calls int
}

func (f *fakeOnCall) CurrentOnCall(context.Context) (domain.OnCallInfo, error) {
	f.calls++
	return f.info, f.err
}

func TestIssueTypesWorkflowStatesAndOnCallAssignment(t *testing.T) {
	svc := newService(t)
	ctx := context.Background()
	project, err := svc.CreateProject(ctx, "alice", domain.CreateProjectInput{Key: "kes", Name: "Kestrel"})
	if err != nil {
		t.Fatalf("project: %v", err)
	}

	// Issue type defaults and validation.
	issue, err := svc.CreateIssue(ctx, "alice", project.Key, domain.CreateWorkItemInput{Title: "Default type"})
	if err != nil || issue.IssueType != string(domain.IssueTypeTask) {
		t.Fatalf("default issue type = %+v, %v", issue, err)
	}
	if _, err := svc.CreateIssue(ctx, "alice", project.Key, domain.CreateWorkItemInput{Title: "Bad", IssueType: "story"}); !errors.Is(err, ErrValidation) {
		t.Fatalf("bad issue type error = %v", err)
	}
	bug, err := svc.CreateIssue(ctx, "alice", project.Key, domain.CreateWorkItemInput{Title: "Bug", IssueType: "BUG"})
	if err != nil || bug.IssueType != string(domain.IssueTypeBug) {
		t.Fatalf("bug = %+v, %v", bug, err)
	}

	// Workflow states.
	for _, state := range []domain.State{domain.StateInProgress, domain.StateInReview, domain.StateBlocked, domain.StateWontFix, domain.StateDuplicate, domain.StateClosed, domain.StateOpen} {
		got, err := svc.UpdateIssue(ctx, "alice", bug.Ref, domain.UpdateWorkItemInput{State: &state})
		if err != nil || got.State != state {
			t.Fatalf("state %s = %+v, %v", state, got, err)
		}
	}
	badState := domain.StateApproved
	if _, err := svc.UpdateIssue(ctx, "alice", bug.Ref, domain.UpdateWorkItemInput{State: &badState}); !errors.Is(err, ErrValidation) {
		t.Fatalf("bad state error = %v", err)
	}
	feature := domain.IssueTypeFeature
	got, err := svc.UpdateIssue(ctx, "alice", bug.Ref, domain.UpdateWorkItemInput{IssueType: &feature})
	if err != nil || got.IssueType != string(domain.IssueTypeFeature) {
		t.Fatalf("update issue type = %+v, %v", got, err)
	}
	badType := domain.IssueType("epic")
	if _, err := svc.UpdateIssue(ctx, "alice", bug.Ref, domain.UpdateWorkItemInput{IssueType: &badType}); !errors.Is(err, ErrValidation) {
		t.Fatalf("bad issue type update = %v", err)
	}
	review, err := svc.CreateReview(ctx, "alice", project.Key, domain.CreateWorkItemInput{Title: "Review", ReviewKind: "code"})
	if err != nil {
		t.Fatalf("review: %v", err)
	}
	if _, err := svc.UpdateReview(ctx, "alice", review.Ref, domain.UpdateWorkItemInput{IssueType: &feature}); !errors.Is(err, ErrValidation) {
		t.Fatalf("issueType on review = %v", err)
	}

	// On-call not configured.
	if svc.OnCallConfigured() {
		t.Fatal("on-call should not be configured by default")
	}
	if _, err := svc.CurrentOnCall(ctx); !errors.Is(err, ErrOnCallNotConfigured) {
		t.Fatalf("unconfigured current oncall = %v", err)
	}
	if _, err := svc.SyncOnCallAssignments(ctx, ""); !errors.Is(err, ErrOnCallNotConfigured) {
		t.Fatalf("unconfigured sync = %v", err)
	}

	// Auto-assign on create and sync active oncall issues.
	provider := &fakeOnCall{info: domain.OnCallInfo{Assignee: "carol", Source: "rotation"}}
	svc.ConfigureOnCall(provider, "")
	if !svc.OnCallConfigured() {
		t.Fatal("on-call should be configured")
	}
	oncallIssue, err := svc.CreateIssue(ctx, "alice", project.Key, domain.CreateWorkItemInput{
		Title: "On-call page", Labels: []string{"oncall"}, IssueType: "bug",
	})
	if err != nil || oncallIssue.Assignee != "carol" {
		t.Fatalf("auto-assigned create = %+v, %v", oncallIssue, err)
	}
	// Explicit assignee wins over auto-assign.
	manual, err := svc.CreateIssue(ctx, "alice", project.Key, domain.CreateWorkItemInput{
		Title: "Manual", Labels: []string{"oncall"}, Assignee: "dave",
	})
	if err != nil || manual.Assignee != "dave" {
		t.Fatalf("manual assignee = %+v, %v", manual, err)
	}
	// Provider failure does not block creation.
	provider.err = errors.New("provider down")
	unassigned, err := svc.CreateIssue(ctx, "alice", project.Key, domain.CreateWorkItemInput{
		Title: "Provider down", Labels: []string{"on-call"},
	})
	if err != nil || unassigned.Assignee != "" {
		t.Fatalf("provider failure create = %+v, %v", unassigned, err)
	}
	// Sync fails while provider errors, and rejects empty assignee.
	if _, err := svc.SyncOnCallAssignments(ctx, "alice"); err == nil {
		t.Fatal("sync with failing provider should fail")
	}
	provider.err = nil
	provider.info = domain.OnCallInfo{}
	if _, err := svc.SyncOnCallAssignments(ctx, "alice"); !errors.Is(err, ErrValidation) {
		t.Fatalf("sync empty assignee = %v", err)
	}

	// Set up active + terminal issues for reconciliation.
	provider.info = domain.OnCallInfo{Assignee: "erin", Source: "override"}
	progress := domain.StateInProgress
	closed := domain.StateWontFix
	active, _ := svc.CreateIssue(ctx, "alice", project.Key, domain.CreateWorkItemInput{Title: "Active", Labels: []string{"on-call"}, Assignee: "old", IssueType: "task"})
	_, _ = svc.UpdateIssue(ctx, "alice", active.Ref, domain.UpdateWorkItemInput{State: &progress})
	terminal, _ := svc.CreateIssue(ctx, "alice", project.Key, domain.CreateWorkItemInput{Title: "Won't fix", Labels: []string{"oncall"}, Assignee: "old"})
	_, _ = svc.UpdateIssue(ctx, "alice", terminal.Ref, domain.UpdateWorkItemInput{State: &closed})
	other, _ := svc.CreateIssue(ctx, "alice", project.Key, domain.CreateWorkItemInput{Title: "Other", Labels: []string{"backend"}, Assignee: "old"})
	_ = other

	res, err := svc.SyncOnCallAssignments(ctx, "")
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if res.Assignee != "erin" || res.Source != "override" || res.Updated < 3 {
		t.Fatalf("sync result = %+v", res)
	}
	gotActive, _ := svc.GetWorkItem(ctx, active.Ref)
	if gotActive.Assignee != "erin" {
		t.Fatalf("active assignee = %q", gotActive.Assignee)
	}
	gotTerminal, _ := svc.GetWorkItem(ctx, terminal.Ref)
	if gotTerminal.Assignee != "old" {
		t.Fatalf("terminal issue should not be reassigned: %q", gotTerminal.Assignee)
	}
	gotOther, _ := svc.GetWorkItem(ctx, other.Ref)
	if gotOther.Assignee != "old" {
		t.Fatalf("non-oncall issue changed: %q", gotOther.Assignee)
	}
	events, _ := svc.ListEvents(ctx, active.Ref)
	foundAuto := false
	for _, ev := range events {
		if ev.Type == "issue.auto_assigned" && ev.Actor == "system:oncall" {
			foundAuto = true
		}
	}
	if !foundAuto {
		t.Fatalf("expected issue.auto_assigned event, got %+v", events)
	}
	// Second pass is a no-op.
	res, err = svc.SyncOnCallAssignments(ctx, "alice")
	if err != nil || res.Updated != 0 {
		t.Fatalf("idempotent sync = %+v, %v", res, err)
	}
	// Custom label matched.
	svc.ConfigureOnCall(provider, "pager")
	custom, err := svc.CreateIssue(ctx, "alice", project.Key, domain.CreateWorkItemInput{Title: "Custom", Labels: []string{"pager"}})
	if err != nil || custom.Assignee != "erin" {
		t.Fatalf("custom label create = %+v, %v", custom, err)
	}
}
