// Package ledger mirrors Kestrel's durable state into a human-readable,
// append-only representation that can live in MonoFS, Git, or a plain
// directory.
package ledger

import (
	"context"
	"strings"

	"github.com/radryc/kestrel/internal/domain"
)

// Ledger is the optional audit/mirror sink. Append and MirrorWorkItem are
// best-effort unless the caller enables required mode.
type Ledger interface {
	Append(ctx context.Context, event domain.Event) error
	MirrorWorkItem(ctx context.Context, project domain.Project, item domain.WorkItem, comments []domain.Comment, links []domain.Link) error
	Close() error
}

// Nop is the ledger used when no directory is configured.
type Nop struct{}

func (Nop) Append(context.Context, domain.Event) error { return nil }

func (Nop) MirrorWorkItem(context.Context, domain.Project, domain.WorkItem, []domain.Comment, []domain.Link) error {
	return nil
}

func (Nop) Close() error { return nil }

// Enabled reports whether a directory was configured.
func Enabled(dir string) bool { return strings.TrimSpace(dir) != "" }
