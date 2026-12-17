// Package sqlite implements store.Store on top of SQLite.
package sqlite

import (
	"context"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"time"

	_ "modernc.org/sqlite"

	"github.com/radryc/kestrel/internal/domain"
	"github.com/radryc/kestrel/internal/store"
)

// schema is embedded at build time.
//
//go:embed schema.sql
var schema string

const timeLayout = time.RFC3339Nano

// Store is a SQLite-backed store. A single connection is used deliberately:
// Kestrel v1 is a single-node service and SQLite serializes writers anyway.
type Store struct {
	db *sql.DB
}

var memorySeq atomic.Uint64

// Open opens (and migrates) a SQLite database at path. Use ":memory:" for tests.
func Open(path string) (*Store, error) {
	if strings.TrimSpace(path) == "" {
		path = ":memory:"
	}

	var dsn string
	if path == ":memory:" {
		dsn = fmt.Sprintf("file:kestrel-%d?mode=memory&cache=shared&_pragma=foreign_keys(1)", memorySeq.Add(1))
	} else {
		dsn = "file:" + path + "?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)"
	}

	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("sqlite: open: %w", err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if _, err := db.ExecContext(ctx, schema); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("sqlite: migrate: %w", err)
	}
	if err := ensureColumn(ctx, db, "work_items", "issue_type", "TEXT NOT NULL DEFAULT 'task'"); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("sqlite: migrate issue_type: %w", err)
	}
	return &Store{db: db}, nil
}

func ensureColumn(ctx context.Context, db *sql.DB, table, column, definition string) error {
	rows, err := db.QueryContext(ctx, "PRAGMA table_info("+table+")")
	if err != nil {
		return err
	}
	found := false
	for rows.Next() {
		var cid int
		var name, ctype string
		var notNull, pk int
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &ctype, &notNull, &dflt, &pk); err != nil {
			_ = rows.Close()
			return err
		}
		if name == column {
			found = true
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if found {
		return nil
	}
	_, err = db.ExecContext(ctx, "ALTER TABLE "+table+" ADD COLUMN "+column+" "+definition)
	return err
}

func (s *Store) Close() error { return s.db.Close() }

// --- projects ---

func (s *Store) CreateProject(ctx context.Context, p domain.Project) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("sqlite: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.ExecContext(ctx, `
		INSERT INTO projects (id, key, name, description, created_by, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		p.ID, p.Key, p.Name, p.Description, p.CreatedBy, tstr(p.CreatedAt), tstr(p.UpdatedAt)); err != nil {
		if isConstraint(err) {
			return store.ErrConflict
		}
		return fmt.Errorf("sqlite: create project: %w", err)
	}
	if p.CreatedBy != "" {
		if _, err := tx.ExecContext(ctx, `
			INSERT OR IGNORE INTO project_members (project_id, principal, role, created_at)
			VALUES (?, ?, ?, ?)`,
			p.ID, p.CreatedBy, string(domain.RoleOwner), tstr(p.CreatedAt)); err != nil {
			return fmt.Errorf("sqlite: create project owner: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("sqlite: commit: %w", err)
	}
	return nil
}

func (s *Store) GetProject(ctx context.Context, key string) (domain.Project, error) {
	var p domain.Project
	var created, updated string
	err := s.db.QueryRowContext(ctx, `
		SELECT id, key, name, description, created_by, created_at, updated_at
		FROM projects WHERE key = ?`, key).
		Scan(&p.ID, &p.Key, &p.Name, &p.Description, &p.CreatedBy, &created, &updated)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Project{}, store.ErrNotFound
	}
	if err != nil {
		return domain.Project{}, fmt.Errorf("sqlite: get project: %w", err)
	}
	p.CreatedAt, p.UpdatedAt = tparse(created), tparse(updated)
	return p, nil
}

func (s *Store) ListProjects(ctx context.Context) ([]domain.Project, error) {
	return s.listProjects(ctx, `SELECT id, key, name, description, created_by, created_at, updated_at
		FROM projects ORDER BY key`)
}

func (s *Store) ListProjectsFor(ctx context.Context, principal string, admin bool) ([]domain.Project, error) {
	if admin {
		return s.ListProjects(ctx)
	}
	return s.listProjects(ctx, `
		SELECT DISTINCT p.id, p.key, p.name, p.description, p.created_by, p.created_at, p.updated_at
		FROM projects p
		LEFT JOIN project_members m ON m.project_id = p.id AND m.principal = ?
		WHERE p.created_by = ? OR m.principal IS NOT NULL
		ORDER BY p.key`, principal, principal)
}

func (s *Store) listProjects(ctx context.Context, query string, args ...any) ([]domain.Project, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("sqlite: list projects: %w", err)
	}
	defer rows.Close()

	out := make([]domain.Project, 0)
	for rows.Next() {
		var p domain.Project
		var created, updated string
		if err := rows.Scan(&p.ID, &p.Key, &p.Name, &p.Description, &p.CreatedBy, &created, &updated); err != nil {
			return nil, fmt.Errorf("sqlite: scan project: %w", err)
		}
		p.CreatedAt, p.UpdatedAt = tparse(created), tparse(updated)
		out = append(out, p)
	}
	return out, rows.Err()
}

// --- project members ---

func (s *Store) GetProjectMember(ctx context.Context, projectID, principal string) (domain.ProjectMember, error) {
	var m domain.ProjectMember
	var role, created string
	err := s.db.QueryRowContext(ctx, `
		SELECT project_id, principal, role, created_at
		FROM project_members WHERE project_id = ? AND principal = ?`, projectID, principal).
		Scan(&m.ProjectID, &m.Principal, &role, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ProjectMember{}, store.ErrNotFound
	}
	if err != nil {
		return domain.ProjectMember{}, fmt.Errorf("sqlite: get project member: %w", err)
	}
	m.Role = domain.ProjectRole(role)
	m.CreatedAt = tparse(created)
	return m, nil
}

func (s *Store) ListProjectMembers(ctx context.Context, projectID string) ([]domain.ProjectMember, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT project_id, principal, role, created_at
		FROM project_members WHERE project_id = ?
		ORDER BY CASE role WHEN 'owner' THEN 0 WHEN 'maintainer' THEN 1 ELSE 2 END, principal`, projectID)
	if err != nil {
		return nil, fmt.Errorf("sqlite: list project members: %w", err)
	}
	defer rows.Close()

	out := make([]domain.ProjectMember, 0)
	for rows.Next() {
		var m domain.ProjectMember
		var role, created string
		if err := rows.Scan(&m.ProjectID, &m.Principal, &role, &created); err != nil {
			return nil, fmt.Errorf("sqlite: scan project member: %w", err)
		}
		m.Role = domain.ProjectRole(role)
		m.CreatedAt = tparse(created)
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) AddProjectMember(ctx context.Context, m domain.ProjectMember) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO project_members (project_id, principal, role, created_at)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(project_id, principal) DO UPDATE SET role = excluded.role`,
		m.ProjectID, m.Principal, string(m.Role), tstr(m.CreatedAt))
	if err != nil {
		if isFK(err) {
			return store.ErrNotFound
		}
		if isConstraint(err) {
			return store.ErrConflict
		}
		return fmt.Errorf("sqlite: add project member: %w", err)
	}
	return nil
}

func (s *Store) RemoveProjectMember(ctx context.Context, projectID, principal string) error {
	res, err := s.db.ExecContext(ctx, `
		DELETE FROM project_members WHERE project_id = ? AND principal = ?`, projectID, principal)
	if err != nil {
		return fmt.Errorf("sqlite: remove project member: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return store.ErrNotFound
	}
	return nil
}

// --- work items ---

func (s *Store) CreateWorkItem(ctx context.Context, item *domain.WorkItem) error {
	labels, err := json.Marshal(item.Labels)
	if err != nil {
		return fmt.Errorf("sqlite: encode labels: %w", err)
	}
	if item.Labels == nil {
		labels = []byte("[]")
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("sqlite: begin: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	var key string
	if err := tx.QueryRowContext(ctx, `SELECT key FROM projects WHERE id = ?`, item.ProjectID).Scan(&key); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return store.ErrNotFound
		}
		return fmt.Errorf("sqlite: project lookup: %w", err)
	}

	var number int
	if err := tx.QueryRowContext(ctx, `
		INSERT INTO sequences (project_id, kind, next) VALUES (?, 'item', 1)
		ON CONFLICT(project_id, kind) DO UPDATE SET next = next + 1
		RETURNING next`, item.ProjectID).Scan(&number); err != nil {
		return fmt.Errorf("sqlite: allocate number: %w", err)
	}
	item.Number = number
	item.Ref = fmt.Sprintf("%s-%d", key, number)

	_, err = tx.ExecContext(ctx, `
		INSERT INTO work_items (
			id, project_id, kind, issue_type, number, title, body, state, priority, assignee,
			labels, review_kind, subject_ref, risk, decision, decided_by, decided_at,
			created_by, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		item.ID, item.ProjectID, string(item.Kind), item.IssueType, item.Number, item.Title, item.Body,
		string(item.State), string(item.Priority), item.Assignee, string(labels),
		item.ReviewKind, item.SubjectRef, item.Risk, item.Decision, item.DecidedBy,
		nullTime(item.DecidedAt), item.CreatedBy, tstr(item.CreatedAt), tstr(item.UpdatedAt))
	if err != nil {
		if isConstraint(err) {
			return store.ErrConflict
		}
		return fmt.Errorf("sqlite: create work item: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("sqlite: commit: %w", err)
	}
	return nil
}

const workItemSelect = `
	SELECT w.id, w.project_id, p.key, w.kind, w.issue_type, w.number, w.title, w.body, w.state,
	       w.priority, w.assignee, w.labels, w.review_kind, w.subject_ref, w.risk,
	       w.decision, w.decided_by, w.decided_at, w.created_by, w.created_at,
	       w.updated_at,
	       (SELECT COUNT(*) FROM comments c WHERE c.work_item_id = w.id)
	FROM work_items w
	JOIN projects p ON p.id = w.project_id`

func (s *Store) GetWorkItem(ctx context.Context, id string) (domain.WorkItem, error) {
	return s.oneWorkItem(ctx, `WHERE w.id = ?`, id)
}

func (s *Store) GetWorkItemByRef(ctx context.Context, ref string) (domain.WorkItem, error) {
	return s.oneWorkItem(ctx, `WHERE w.id = ? OR (p.key || '-' || w.number) = ?`, ref, ref)
}

func (s *Store) oneWorkItem(ctx context.Context, where string, args ...any) (domain.WorkItem, error) {
	row := s.db.QueryRowContext(ctx, workItemSelect+" "+where, args...)
	item, err := scanWorkItem(row)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.WorkItem{}, store.ErrNotFound
	}
	if err != nil {
		return domain.WorkItem{}, fmt.Errorf("sqlite: get work item: %w", err)
	}
	if item.Kind == domain.KindReview {
		item.Votes, _ = s.ListVotes(ctx, item.ID)
		item.Checks, _ = s.ListChecks(ctx, item.ID)
	}
	return item, nil
}

func (s *Store) ListWorkItems(ctx context.Context, f store.WorkItemFilter) ([]domain.WorkItem, error) {
	limit := f.Limit
	if limit <= 0 {
		limit = 100
	}
	if limit > 500 {
		limit = 500
	}

	var where []string
	var args []any
	if f.ProjectKey != "" {
		where = append(where, "p.key = ?")
		args = append(args, f.ProjectKey)
	}
	if f.Kind != "" {
		where = append(where, "w.kind = ?")
		args = append(args, string(f.Kind))
	}
	if len(f.States) > 0 {
		placeholders := make([]string, 0, len(f.States))
		for _, st := range f.States {
			placeholders = append(placeholders, "?")
			args = append(args, string(st))
		}
		where = append(where, "w.state IN ("+strings.Join(placeholders, ",")+")")
	}
	if f.ReviewKind != "" {
		where = append(where, "w.review_kind = ?")
		args = append(args, string(f.ReviewKind))
	}
	if f.Assignee != "" {
		where = append(where, "w.assignee = ?")
		args = append(args, f.Assignee)
	}
	if f.VisibleTo != "" {
		where = append(where, `(p.created_by = ? OR EXISTS (
			SELECT 1 FROM project_members m WHERE m.project_id = p.id AND m.principal = ?))`)
		args = append(args, f.VisibleTo, f.VisibleTo)
	}

	query := workItemSelect
	if len(where) > 0 {
		query += " WHERE " + strings.Join(where, " AND ")
	}
	query += " ORDER BY w.updated_at DESC LIMIT ?"
	args = append(args, limit)

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("sqlite: list work items: %w", err)
	}
	defer rows.Close()

	out := make([]domain.WorkItem, 0)
	for rows.Next() {
		item, err := scanWorkItem(rows)
		if err != nil {
			return nil, fmt.Errorf("sqlite: scan work item: %w", err)
		}
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	// Reviews carry their votes/checks in list responses so board cards and the
	// inbox can show readiness without a detail fetch per row. The single
	// SQLite connection requires the cursor above to be closed first.
	for i := range out {
		if out[i].Kind != domain.KindReview {
			continue
		}
		out[i].Votes, _ = s.ListVotes(ctx, out[i].ID)
		out[i].Checks, _ = s.ListChecks(ctx, out[i].ID)
	}
	return out, nil
}

func (s *Store) UpdateWorkItem(ctx context.Context, item domain.WorkItem) error {
	labels, err := json.Marshal(item.Labels)
	if err != nil {
		return fmt.Errorf("sqlite: encode labels: %w", err)
	}
	if item.Labels == nil {
		labels = []byte("[]")
	}
	res, err := s.db.ExecContext(ctx, `
		UPDATE work_items SET
			title = ?, body = ?, state = ?, priority = ?, assignee = ?, labels = ?,
			issue_type = ?, review_kind = ?, subject_ref = ?, risk = ?, decision = ?, decided_by = ?,
			decided_at = ?, updated_at = ?
		WHERE id = ?`,
		item.Title, item.Body, string(item.State), string(item.Priority), item.Assignee,
		string(labels), item.IssueType, item.ReviewKind, item.SubjectRef, item.Risk, item.Decision,
		item.DecidedBy, nullTime(item.DecidedAt), tstr(item.UpdatedAt), item.ID)
	if err != nil {
		return fmt.Errorf("sqlite: update work item: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return store.ErrNotFound
	}
	return nil
}

// --- comments / links / events ---

func (s *Store) AddComment(ctx context.Context, c domain.Comment) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO comments (id, work_item_id, author, body, anchor, created_at)
		VALUES (?, ?, ?, ?, ?, ?)`,
		c.ID, c.WorkItemID, c.Author, c.Body, c.Anchor, tstr(c.CreatedAt))
	if err != nil {
		if isFK(err) {
			return store.ErrNotFound
		}
		return fmt.Errorf("sqlite: add comment: %w", err)
	}
	return nil
}

func (s *Store) ListComments(ctx context.Context, workItemID string) ([]domain.Comment, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, work_item_id, author, body, anchor, created_at
		FROM comments WHERE work_item_id = ? ORDER BY created_at`, workItemID)
	if err != nil {
		return nil, fmt.Errorf("sqlite: list comments: %w", err)
	}
	defer rows.Close()

	out := make([]domain.Comment, 0)
	for rows.Next() {
		var c domain.Comment
		var created string
		if err := rows.Scan(&c.ID, &c.WorkItemID, &c.Author, &c.Body, &c.Anchor, &created); err != nil {
			return nil, fmt.Errorf("sqlite: scan comment: %w", err)
		}
		c.CreatedAt = tparse(created)
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) AddLink(ctx context.Context, l domain.Link) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO links (id, work_item_id, kind, ref, label, created_by, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		l.ID, l.WorkItemID, string(l.Kind), l.Ref, l.Label, l.CreatedBy, tstr(l.CreatedAt))
	if err != nil {
		if isFK(err) {
			return store.ErrNotFound
		}
		return fmt.Errorf("sqlite: add link: %w", err)
	}
	return nil
}

func (s *Store) ListLinks(ctx context.Context, workItemID string) ([]domain.Link, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, work_item_id, kind, ref, label, created_by, created_at
		FROM links WHERE work_item_id = ? ORDER BY created_at`, workItemID)
	if err != nil {
		return nil, fmt.Errorf("sqlite: list links: %w", err)
	}
	defer rows.Close()

	out := make([]domain.Link, 0)
	for rows.Next() {
		var l domain.Link
		var kind, created string
		if err := rows.Scan(&l.ID, &l.WorkItemID, &kind, &l.Ref, &l.Label, &l.CreatedBy, &created); err != nil {
			return nil, fmt.Errorf("sqlite: scan link: %w", err)
		}
		l.Kind = domain.LinkKind(kind)
		l.CreatedAt = tparse(created)
		out = append(out, l)
	}
	return out, rows.Err()
}

func (s *Store) AddEvent(ctx context.Context, e domain.Event) error {
	payload := "{}"
	if len(e.Payload) > 0 {
		payload = string(e.Payload)
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO events (id, work_item_id, type, actor, payload, created_at)
		VALUES (?, ?, ?, ?, ?, ?)`,
		e.ID, e.WorkItemID, e.Type, e.Actor, payload, tstr(e.CreatedAt))
	if err != nil {
		return fmt.Errorf("sqlite: add event: %w", err)
	}
	return nil
}

func (s *Store) ListEvents(ctx context.Context, workItemID string, limit int) ([]domain.Event, error) {
	if limit <= 0 {
		limit = 200
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, work_item_id, type, actor, payload, created_at
		FROM events WHERE work_item_id = ? ORDER BY created_at DESC LIMIT ?`, workItemID, limit)
	if err != nil {
		return nil, fmt.Errorf("sqlite: list events: %w", err)
	}
	return scanEvents(rows)
}

func (s *Store) RecentEvents(ctx context.Context, limit int) ([]domain.Event, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, work_item_id, type, actor, payload, created_at
		FROM events ORDER BY created_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("sqlite: recent events: %w", err)
	}
	return scanEvents(rows)
}

func (s *Store) RecentEventsFor(ctx context.Context, principal string, admin bool, limit int) ([]domain.Event, error) {
	if admin {
		return s.RecentEvents(ctx, limit)
	}
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT e.id, e.work_item_id, e.type, e.actor, e.payload, e.created_at
		FROM events e
		JOIN work_items w ON w.id = e.work_item_id
		JOIN projects p ON p.id = w.project_id
		WHERE p.created_by = ? OR EXISTS (
			SELECT 1 FROM project_members m WHERE m.project_id = p.id AND m.principal = ?)
		ORDER BY e.created_at DESC LIMIT ?`, principal, principal, limit)
	if err != nil {
		return nil, fmt.Errorf("sqlite: recent events for principal: %w", err)
	}
	return scanEvents(rows)
}

func scanEvents(rows *sql.Rows) ([]domain.Event, error) {
	defer rows.Close()
	out := make([]domain.Event, 0)
	for rows.Next() {
		var e domain.Event
		var payload, created string
		if err := rows.Scan(&e.ID, &e.WorkItemID, &e.Type, &e.Actor, &payload, &created); err != nil {
			return nil, fmt.Errorf("sqlite: scan event: %w", err)
		}
		e.Payload = json.RawMessage(payload)
		e.CreatedAt = tparse(created)
		out = append(out, e)
	}
	return out, rows.Err()
}

// --- review votes / checks ---

func (s *Store) UpsertVote(ctx context.Context, v domain.Vote) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO review_votes (review_id, principal, decision, comment, created_at)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(review_id, principal) DO UPDATE SET
			decision = excluded.decision,
			comment = excluded.comment,
			created_at = excluded.created_at`,
		v.ReviewID, v.Principal, string(v.Decision), v.Comment, tstr(v.CreatedAt))
	if err != nil {
		if isFK(err) {
			return store.ErrNotFound
		}
		return fmt.Errorf("sqlite: upsert vote: %w", err)
	}
	return nil
}

func (s *Store) ListVotes(ctx context.Context, reviewID string) ([]domain.Vote, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT review_id, principal, decision, comment, created_at
		FROM review_votes WHERE review_id = ? ORDER BY created_at`, reviewID)
	if err != nil {
		return nil, fmt.Errorf("sqlite: list votes: %w", err)
	}
	defer rows.Close()

	out := make([]domain.Vote, 0)
	for rows.Next() {
		var v domain.Vote
		var decision, created string
		if err := rows.Scan(&v.ReviewID, &v.Principal, &decision, &v.Comment, &created); err != nil {
			return nil, fmt.Errorf("sqlite: scan vote: %w", err)
		}
		v.Decision = domain.VoteDecision(decision)
		v.CreatedAt = tparse(created)
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s *Store) UpsertCheck(ctx context.Context, c domain.Check) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO review_checks (review_id, name, status, detail, updated_at)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(review_id, name) DO UPDATE SET
			status = excluded.status,
			detail = excluded.detail,
			updated_at = excluded.updated_at`,
		c.ReviewID, c.Name, string(c.Status), c.Detail, tstr(c.UpdatedAt))
	if err != nil {
		if isFK(err) {
			return store.ErrNotFound
		}
		return fmt.Errorf("sqlite: upsert check: %w", err)
	}
	return nil
}

func (s *Store) ListChecks(ctx context.Context, reviewID string) ([]domain.Check, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT review_id, name, status, detail, updated_at
		FROM review_checks WHERE review_id = ? ORDER BY name`, reviewID)
	if err != nil {
		return nil, fmt.Errorf("sqlite: list checks: %w", err)
	}
	defer rows.Close()

	out := make([]domain.Check, 0)
	for rows.Next() {
		var c domain.Check
		var status, updated string
		if err := rows.Scan(&c.ReviewID, &c.Name, &status, &c.Detail, &updated); err != nil {
			return nil, fmt.Errorf("sqlite: scan check: %w", err)
		}
		c.Status = domain.CheckStatus(status)
		c.UpdatedAt = tparse(updated)
		out = append(out, c)
	}
	return out, rows.Err()
}

// --- inbox ---

func (s *Store) Inbox(ctx context.Context, principal string) (domain.Inbox, error) {
	return s.InboxFor(ctx, principal, false)
}

func (s *Store) InboxFor(ctx context.Context, principal string, admin bool) (domain.Inbox, error) {
	inbox := domain.Inbox{
		Principal:      principal,
		Assigned:       []domain.WorkItem{},
		ReviewQueue:    []domain.WorkItem{},
		FailingChecks:  []domain.WorkItem{},
		RecentActivity: []domain.Event{},
	}

	assignedFilter := store.WorkItemFilter{
		Kind: domain.KindIssue, States: domain.ActiveIssueStates(),
		Assignee: principal, Limit: 50,
	}
	queueFilter := store.WorkItemFilter{
		Kind: domain.KindReview, States: []domain.State{domain.StateOpen}, Limit: 50,
	}
	if !admin {
		assignedFilter.VisibleTo = principal
		queueFilter.VisibleTo = principal
	}
	assigned, err := s.ListWorkItems(ctx, assignedFilter)
	if err != nil {
		return domain.Inbox{}, err
	}
	queue, err := s.ListWorkItems(ctx, queueFilter)
	if err != nil {
		return domain.Inbox{}, err
	}
	recent, err := s.RecentEventsFor(ctx, principal, admin, 20)
	if err != nil {
		return domain.Inbox{}, err
	}

	inbox.Assigned = assigned
	inbox.ReviewQueue = queue
	inbox.RecentActivity = recent

	failingQuery := `
		SELECT DISTINCT w.id
		FROM work_items w
		JOIN review_checks c ON c.review_id = w.id
		WHERE c.status = 'failing' AND w.state = 'open'
		ORDER BY w.updated_at DESC LIMIT 20`
	var failingArgs []any
	if !admin {
		failingQuery = `
		SELECT DISTINCT w.id
		FROM work_items w
		JOIN review_checks c ON c.review_id = w.id
		JOIN projects p ON p.id = w.project_id
		WHERE c.status = 'failing' AND w.state = 'open'
		  AND (p.created_by = ? OR EXISTS (
		      SELECT 1 FROM project_members m WHERE m.project_id = p.id AND m.principal = ?))
		ORDER BY w.updated_at DESC LIMIT 20`
		failingArgs = []any{principal, principal}
	}
	rows, err := s.db.QueryContext(ctx, failingQuery, failingArgs...)
	if err != nil {
		return domain.Inbox{}, fmt.Errorf("sqlite: inbox failing checks: %w", err)
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return domain.Inbox{}, fmt.Errorf("sqlite: scan failing id: %w", err)
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return domain.Inbox{}, err
	}
	for _, id := range ids {
		item, err := s.GetWorkItem(ctx, id)
		if err == nil {
			inbox.FailingChecks = append(inbox.FailingChecks, item)
		}
	}
	return inbox, nil
}

// --- scan helpers ---

type rowScanner interface {
	Scan(dest ...any) error
}

func scanWorkItem(sc rowScanner) (domain.WorkItem, error) {
	var item domain.WorkItem
	var projectKey, kind, state, priority, labels string
	var created, updated string
	var decidedAt sql.NullString

	err := sc.Scan(
		&item.ID, &item.ProjectID, &projectKey, &kind, &item.IssueType, &item.Number, &item.Title,
		&item.Body, &state, &priority, &item.Assignee, &labels, &item.ReviewKind,
		&item.SubjectRef, &item.Risk, &item.Decision, &item.DecidedBy, &decidedAt,
		&item.CreatedBy, &created, &updated, &item.CommentCount,
	)
	if err != nil {
		return domain.WorkItem{}, err
	}

	item.ProjectKey = projectKey
	item.Kind = domain.Kind(kind)
	item.State = domain.State(state)
	item.Priority = domain.Priority(priority)
	item.Ref = fmt.Sprintf("%s-%d", projectKey, item.Number)
	item.CreatedAt = tparse(created)
	item.UpdatedAt = tparse(updated)
	item.DecidedAt = parseNullTime(decidedAt)
	if err := json.Unmarshal([]byte(labels), &item.Labels); err != nil || item.Labels == nil {
		item.Labels = []string{}
	}
	return item, nil
}

func tstr(t time.Time) string { return t.UTC().Format(timeLayout) }

func tparse(s string) time.Time {
	t, err := time.Parse(timeLayout, s)
	if err != nil {
		return time.Time{}
	}
	return t
}

func nullTime(t *time.Time) any {
	if t == nil {
		return nil
	}
	return tstr(*t)
}

func parseNullTime(v sql.NullString) *time.Time {
	if !v.Valid || v.String == "" {
		return nil
	}
	t := tparse(v.String)
	return &t
}

func isConstraint(err error) bool {
	return err != nil && (strings.Contains(err.Error(), "UNIQUE constraint failed") ||
		strings.Contains(err.Error(), "constraint failed"))
}

func isFK(err error) bool {
	return err != nil && strings.Contains(err.Error(), "FOREIGN KEY constraint failed")
}
