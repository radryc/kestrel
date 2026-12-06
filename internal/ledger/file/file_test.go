package file

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/radryc/kestrel/internal/domain"
)

func TestAppendAndMirror(t *testing.T) {
	root := t.TempDir()
	led, err := New(root)
	if err != nil {
		t.Fatalf("new ledger: %v", err)
	}

	now := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	event := domain.Event{
		ID: "evt_1", WorkItemID: "wi_1", Type: "issue.created", Actor: "alice",
		Payload: []byte(`{"ref":"kes-1"}`), CreatedAt: now,
	}
	if err := led.Append(context.Background(), event); err != nil {
		t.Fatalf("append: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(root, "events", "2026-12-06.ndjson"))
	if err != nil {
		t.Fatalf("read event log: %v", err)
	}
	if !strings.Contains(string(raw), `"issue.created"`) || !strings.Contains(string(raw), `"ref":"kes-1"`) {
		t.Fatalf("event log = %s", raw)
	}

	project := domain.Project{Key: "kes"}
	item := domain.WorkItem{
		ID: "wi_1", Ref: "kes-1", Kind: domain.KindIssue, Number: 1,
		Title: "Broken deploy", Body: "Everything is on fire.", State: domain.StateOpen,
		Priority: domain.PriorityHigh, Labels: []string{"backend"},
		CreatedBy: "alice", CreatedAt: now, UpdatedAt: now,
	}
	comments := []domain.Comment{{Author: "bob", Body: "on it", CreatedAt: now}}
	links := []domain.Link{{Kind: domain.LinkTrace, Ref: "trace://abc", Label: "failing trace"}}
	if err := led.MirrorWorkItem(context.Background(), project, item, comments, links); err != nil {
		t.Fatalf("mirror: %v", err)
	}
	md, err := os.ReadFile(filepath.Join(root, "projects", "kes", "issues", "1.md"))
	if err != nil {
		t.Fatalf("read markdown: %v", err)
	}
	for _, want := range []string{"# kes-1: Broken deploy", "**bob**", "trace://abc", "state: \"open\""} {
		if !strings.Contains(string(md), want) {
			t.Fatalf("markdown missing %q:\n%s", want, md)
		}
	}
}

func TestSafePaths(t *testing.T) {
	if got := safe("../../etc/passwd"); strings.Contains(got, "/") || strings.Contains(got, "..") {
		t.Fatalf("unsafe segment: %q", got)
	}
	if got := safe("Kes-trel_1"); got != "kes-trel_1" {
		t.Fatalf("safe = %q", got)
	}
}

func TestNewErrorsAndClose(t *testing.T) {
	if _, err := New(""); err == nil {
		t.Fatal("empty root should fail")
	}
	file := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := New(file); err == nil {
		t.Fatal("file root should fail")
	}
	led, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := led.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
}

func TestAppendAndMirrorErrors(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	led, err := New(root)
	if err != nil {
		t.Fatal(err)
	}

	if err := led.Append(ctx, domain.Event{ID: "e", CreatedAt: now()}); err != nil {
		t.Fatalf("append empty payload: %v", err)
	}

	// Replace the events directory with a file so append cannot open its log.
	if err := os.RemoveAll(filepath.Join(root, "events")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "events"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := led.Append(ctx, domain.Event{ID: "e", CreatedAt: now()}); err == nil {
		t.Fatal("append with file events should fail")
	}

	// Replace the projects/<key> path with a file so mirror cannot create dirs.
	if err := os.WriteFile(filepath.Join(root, "projects", "kes"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	project := domain.Project{Key: "kes"}
	item := domain.WorkItem{Ref: "kes-1", Kind: domain.KindIssue, Number: 1, Title: "x"}
	if err := led.MirrorWorkItem(ctx, project, item, nil, nil); err == nil {
		t.Fatal("mirror with file project should fail")
	}
}

func TestMirrorReviewFields(t *testing.T) {
	root := t.TempDir()
	led, err := New(root)
	if err != nil {
		t.Fatal(err)
	}
	now := now()
	item := domain.WorkItem{
		Ref: "kes-2", Kind: domain.KindReview, Number: 2, Title: "Deploy", Body: "body",
		State: domain.StateApproved, Priority: domain.PriorityHigh, Assignee: "alice",
		ReviewKind: "deploy", SubjectRef: "guardian://prod/x", Risk: "high",
		Decision: "approve", DecidedBy: "alice", CreatedBy: "bob",
		CreatedAt: now, UpdatedAt: now,
	}
	if err := led.MirrorWorkItem(context.Background(), domain.Project{Key: "kes"}, item,
		[]domain.Comment{{Author: "carol", Body: "lgtm", CreatedAt: now}},
		[]domain.Link{{Kind: domain.LinkDeploy, Ref: "deploy://x", Label: "deploy"}},
	); err != nil {
		t.Fatalf("mirror review: %v", err)
	}
	md, err := os.ReadFile(filepath.Join(root, "projects", "kes", "reviews", "2.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"reviewKind: \"deploy\"", "subjectRef: \"guardian://prod/x\"", "decision: \"approve\"", "lgtm", "deploy://x"} {
		if !strings.Contains(string(md), want) {
			t.Fatalf("markdown missing %q:\n%s", want, md)
		}
	}
}

func now() time.Time { return time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC) }
