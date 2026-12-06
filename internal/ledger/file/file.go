// Package file implements ledger.Ledger against a local directory. In Strata
// the same directory can be a MonoFS mount.
package file

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/radryc/kestrel/internal/domain"
)

// Ledger writes an NDJSON event stream and Markdown work-item projections.
type Ledger struct {
	root string
	mu   sync.Mutex
}

// New creates the ledger root and its base directories.
func New(root string) (*Ledger, error) {
	root = strings.TrimSpace(root)
	if root == "" {
		return nil, fmt.Errorf("ledger: root is required")
	}
	for _, dir := range []string{root, filepath.Join(root, "events"), filepath.Join(root, "projects")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("ledger: create %s: %w", dir, err)
		}
	}
	return &Ledger{root: root}, nil
}

func (l *Ledger) Close() error { return nil }

// Append writes one JSON event to a per-day NDJSON file.
func (l *Ledger) Append(_ context.Context, event domain.Event) error {
	payload := event.Payload
	if len(payload) == 0 {
		payload = json.RawMessage(`{}`)
	}
	line, err := json.Marshal(struct {
		ID         string          `json:"id"`
		WorkItemID string          `json:"workItemId"`
		Type       string          `json:"type"`
		Actor      string          `json:"actor"`
		Payload    json.RawMessage `json:"payload"`
		CreatedAt  time.Time       `json:"createdAt"`
	}{event.ID, event.WorkItemID, event.Type, event.Actor, payload, event.CreatedAt})
	if err != nil {
		return fmt.Errorf("ledger: encode event: %w", err)
	}

	day := event.CreatedAt.UTC().Format("2006-01-02")
	path := filepath.Join(l.root, "events", day+".ndjson")

	l.mu.Lock()
	defer l.mu.Unlock()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return fmt.Errorf("ledger: open event log: %w", err)
	}
	defer f.Close()
	if _, err := f.Write(append(line, '\n')); err != nil {
		return fmt.Errorf("ledger: write event: %w", err)
	}
	return nil
}

// MirrorWorkItem writes a Markdown projection with YAML front matter.
func (l *Ledger) MirrorWorkItem(_ context.Context, project domain.Project, item domain.WorkItem, comments []domain.Comment, links []domain.Link) error {
	subdir := "issues"
	if item.Kind == domain.KindReview {
		subdir = "reviews"
	}
	dir := filepath.Join(l.root, "projects", safe(project.Key), subdir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("ledger: create item dir: %w", err)
	}
	path := filepath.Join(dir, fmt.Sprintf("%d.md", item.Number))

	var b strings.Builder
	b.WriteString("---\n")
	fmt.Fprintf(&b, "id: %s\n", quoted(item.ID))
	fmt.Fprintf(&b, "ref: %s\n", quoted(item.Ref))
	fmt.Fprintf(&b, "kind: %s\n", quoted(string(item.Kind)))
	fmt.Fprintf(&b, "state: %s\n", quoted(string(item.State)))
	fmt.Fprintf(&b, "priority: %s\n", quoted(string(item.Priority)))
	fmt.Fprintf(&b, "assignee: %s\n", quoted(item.Assignee))
	labels, _ := json.Marshal(item.Labels)
	fmt.Fprintf(&b, "labels: %s\n", labels)
	if item.Kind == domain.KindReview {
		fmt.Fprintf(&b, "reviewKind: %s\n", quoted(item.ReviewKind))
		fmt.Fprintf(&b, "subjectRef: %s\n", quoted(item.SubjectRef))
		fmt.Fprintf(&b, "risk: %s\n", quoted(item.Risk))
		if item.Decision != "" {
			fmt.Fprintf(&b, "decision: %s\n", quoted(item.Decision))
			fmt.Fprintf(&b, "decidedBy: %s\n", quoted(item.DecidedBy))
		}
	}
	fmt.Fprintf(&b, "createdBy: %s\n", quoted(item.CreatedBy))
	fmt.Fprintf(&b, "createdAt: %s\n", quoted(item.CreatedAt.UTC().Format(time.RFC3339)))
	fmt.Fprintf(&b, "updatedAt: %s\n", quoted(item.UpdatedAt.UTC().Format(time.RFC3339)))
	b.WriteString("---\n\n")
	fmt.Fprintf(&b, "# %s: %s\n\n", item.Ref, item.Title)
	if strings.TrimSpace(item.Body) != "" {
		b.WriteString(strings.TrimSpace(item.Body))
		b.WriteString("\n")
	}

	if len(links) > 0 {
		b.WriteString("\n## Links\n\n")
		for _, link := range links {
			label := link.Label
			if label == "" {
				label = link.Ref
			}
			fmt.Fprintf(&b, "- `%s` — %s (%s)\n", link.Kind, label, link.Ref)
		}
	}

	if len(comments) > 0 {
		b.WriteString("\n## Thread\n\n")
		for _, c := range comments {
			fmt.Fprintf(&b, "**%s** · %s\n\n%s\n\n", c.Author, c.CreatedAt.UTC().Format(time.RFC3339), strings.TrimSpace(c.Body))
		}
	}

	l.mu.Lock()
	defer l.mu.Unlock()
	if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
		return fmt.Errorf("ledger: write item: %w", err)
	}
	return nil
}

func quoted(s string) string { return strconv.Quote(s) }

func safe(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" {
		return "unknown"
	}
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-', r == '_':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	return b.String()
}
