package sqlite

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/radryc/kestrel/internal/domain"
	"github.com/radryc/kestrel/internal/store"
)

func TestIssueTypeWorkflowAndInboxActiveStates(t *testing.T) {
	st := newStore(t)
	project := seedProject(t, st, "kes")
	ctx := context.Background()

	issue := item(project, "wi_bug", domain.KindIssue, "Broken deploy")
	issue.IssueType = string(domain.IssueTypeBug)
	issue.State = domain.StateInProgress
	issue.Assignee = "alice"
	if err := st.CreateWorkItem(ctx, &issue); err != nil {
		t.Fatalf("create issue: %v", err)
	}
	got, err := st.GetWorkItem(ctx, issue.ID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.IssueType != string(domain.IssueTypeBug) || got.State != domain.StateInProgress {
		t.Fatalf("got = %+v", got)
	}

	got.IssueType = string(domain.IssueTypeFeature)
	got.State = domain.StateWontFix
	if err := st.UpdateWorkItem(ctx, got); err != nil {
		t.Fatalf("update: %v", err)
	}
	updated, err := st.GetWorkItemByRef(ctx, issue.Ref)
	if err != nil || updated.IssueType != string(domain.IssueTypeFeature) || updated.State != domain.StateWontFix {
		t.Fatalf("updated = %+v, %v", updated, err)
	}

	// Active issue states show up in the assignee inbox; done states do not.
	active := item(project, "wi_active", domain.KindIssue, "In progress")
	active.State = domain.StateBlocked
	active.Assignee = "alice"
	if err := st.CreateWorkItem(ctx, &active); err != nil {
		t.Fatalf("active: %v", err)
	}
	inbox, err := st.Inbox(ctx, "alice")
	if err != nil {
		t.Fatalf("inbox: %v", err)
	}
	if len(inbox.Assigned) != 1 || inbox.Assigned[0].ID != active.ID {
		t.Fatalf("assigned = %+v", inbox.Assigned)
	}

	items, err := st.ListWorkItems(ctx, store.WorkItemFilter{
		Kind:   domain.KindIssue,
		States: domain.ActiveIssueStates(),
		Limit:  10,
	})
	if err != nil || len(items) != 1 {
		t.Fatalf("active list = %+v, %v", items, err)
	}
}

func TestOpenMigratesOldWorkItemsTable(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "old.db")
	db, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatalf("open raw: %v", err)
	}
	oldSchema := `
CREATE TABLE projects (
  id TEXT PRIMARY KEY, key TEXT NOT NULL UNIQUE, name TEXT NOT NULL,
  description TEXT NOT NULL DEFAULT '', created_by TEXT NOT NULL,
  created_at TEXT NOT NULL, updated_at TEXT NOT NULL
);
CREATE TABLE work_items (
  id TEXT PRIMARY KEY,
  project_id TEXT NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN ('issue', 'review')),
  number INTEGER NOT NULL,
  title TEXT NOT NULL,
  body TEXT NOT NULL DEFAULT '',
  state TEXT NOT NULL,
  priority TEXT NOT NULL DEFAULT 'medium',
  assignee TEXT NOT NULL DEFAULT '',
  labels TEXT NOT NULL DEFAULT '[]',
  review_kind TEXT NOT NULL DEFAULT '',
  subject_ref TEXT NOT NULL DEFAULT '',
  risk TEXT NOT NULL DEFAULT '',
  decision TEXT NOT NULL DEFAULT '',
  decided_by TEXT NOT NULL DEFAULT '',
  decided_at TEXT,
  created_by TEXT NOT NULL,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  UNIQUE (project_id, kind, number)
);`
	if _, err := db.Exec(oldSchema); err != nil {
		t.Fatalf("old schema: %v", err)
	}
	_ = db.Close()

	st, err := Open(path)
	if err != nil {
		t.Fatalf("open migrated: %v", err)
	}
	defer st.Close()
	var count int
	if err := st.db.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('work_items') WHERE name = 'issue_type'`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("issue_type column count = %d, %v", count, err)
	}
	// Existing rows receive the default issue type.
	now := time.Now().UTC()
	project := domain.Project{ID: "prj_old", Key: "old", Name: "Old", CreatedBy: "alice", CreatedAt: now, UpdatedAt: now}
	if err := st.CreateProject(context.Background(), project); err != nil {
		t.Fatalf("project: %v", err)
	}
	legacy := domain.WorkItem{
		ID: "wi_old", ProjectID: project.ID, Kind: domain.KindIssue, Title: "Legacy",
		State: domain.StateOpen, Priority: domain.PriorityMedium, CreatedBy: "alice",
		CreatedAt: now, UpdatedAt: now,
	}
	// Simulate a pre-migration row by inserting without issue_type through raw SQL.
	if _, err := st.db.Exec(`INSERT INTO work_items (id, project_id, kind, number, title, body, state, priority, assignee, labels, review_kind, subject_ref, risk, decision, decided_by, decided_at, created_by, created_at, updated_at)
		VALUES (?, ?, ?, 1, ?, '', 'open', 'medium', '', '[]', '', '', '', '', '', NULL, 'alice', ?, ?)`,
		legacy.ID, legacy.ProjectID, string(legacy.Kind), legacy.Title, tstr(now), tstr(now)); err != nil {
		t.Fatalf("insert legacy: %v", err)
	}
	got, err := st.GetWorkItem(context.Background(), legacy.ID)
	if err != nil || got.IssueType != "task" {
		t.Fatalf("legacy item = %+v, %v", got, err)
	}
}
