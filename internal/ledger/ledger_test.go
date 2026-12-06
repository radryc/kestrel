package ledger

import (
	"context"
	"testing"

	"github.com/radryc/kestrel/internal/domain"
)

func TestNopAndEnabled(t *testing.T) {
	ctx := context.Background()
	var n Nop
	if err := n.Append(ctx, domain.Event{}); err != nil {
		t.Fatalf("append: %v", err)
	}
	if err := n.MirrorWorkItem(ctx, domain.Project{}, domain.WorkItem{}, nil, nil); err != nil {
		t.Fatalf("mirror: %v", err)
	}
	if err := n.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	if Enabled("") {
		t.Fatal("empty dir must be disabled")
	}
	if !Enabled(" /tmp/ledger ") {
		t.Fatal("non-empty dir must be enabled")
	}
}
