package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/radryc/kestrel/internal/auth"
	"github.com/radryc/kestrel/internal/config"
	"github.com/radryc/kestrel/internal/domain"
	"github.com/radryc/kestrel/internal/ledger"
	"github.com/radryc/kestrel/internal/service"
	"github.com/radryc/kestrel/internal/store/sqlite"
)

type apiOnCall struct {
	info domain.OnCallInfo
	err  error
}

func (p *apiOnCall) CurrentOnCall(context.Context) (domain.OnCallInfo, error) {
	return p.info, p.err
}

func newAPIClientWithService(t *testing.T) (*client, *service.Service) {
	t.Helper()
	st, err := sqlite.Open(":memory:")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	svc := service.New(st, ledger.Nop{}, false, slog.Default())
	cfg := config.Config{AuthMode: "dev"}
	authr, err := auth.New(context.Background(), cfg, slog.Default())
	if err != nil {
		t.Fatalf("auth: %v", err)
	}
	h := New(cfg, svc, slog.Default(), nil, authr).Handler()
	return &client{t: t, h: h, principal: "alice"}, svc
}

func TestAPIIssueTypesWorkflowStatesAndOnCall(t *testing.T) {
	c, svc := newAPIClientWithService(t)

	if rec := c.do(http.MethodGet, "/api/v1/oncall", ""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"configured":false`) {
		t.Fatalf("unconfigured oncall status = %d %s", rec.Code, rec.Body)
	}
	if rec := c.do(http.MethodPost, "/api/v1/oncall/sync", ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("unconfigured sync = %d %s", rec.Code, rec.Body)
	}

	if rec := c.do(http.MethodPost, "/api/v1/projects", `{"key":"kes","name":"Kestrel"}`); rec.Code != http.StatusCreated {
		t.Fatalf("project = %d: %s", rec.Code, rec.Body)
	}

	provider := &apiOnCall{info: domain.OnCallInfo{Assignee: "alice", Source: "rotation"}}
	svc.ConfigureOnCall(provider, "")

	rec := c.do(http.MethodPost, "/api/v1/projects/kes/issues", `{"title":"On-call bug","issueType":"bug","labels":["oncall"]}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create issue = %d: %s", rec.Code, rec.Body)
	}
	var issue domain.WorkItem
	c.decode(rec, &issue)
	if issue.IssueType != "bug" || issue.Assignee != "alice" {
		t.Fatalf("created issue = %+v", issue)
	}

	rec = c.do(http.MethodGet, "/api/v1/oncall", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"assignee":"alice"`) {
		t.Fatalf("oncall status = %d %s", rec.Code, rec.Body)
	}

	// Manual issue for state/type patch and reassignment.
	rec = c.do(http.MethodPost, "/api/v1/projects/kes/issues", `{"title":"Feature request","issueType":"feature","assignee":"bob","labels":["oncall"]}`)
	var second domain.WorkItem
	c.decode(rec, &second)
	rec = c.do(http.MethodPatch, "/api/v1/issues/"+second.Ref, `{"state":"in_progress","issueType":"task"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("patch issue = %d: %s", rec.Code, rec.Body)
	}
	var patched domain.WorkItem
	c.decode(rec, &patched)
	if patched.State != domain.StateInProgress || patched.IssueType != "task" {
		t.Fatalf("patched = %+v", patched)
	}
	for _, body := range []string{`{"state":"approved"}`, `{"issueType":"epic"}`} {
		if rec := c.do(http.MethodPatch, "/api/v1/issues/"+second.Ref, body); rec.Code != http.StatusBadRequest {
			t.Fatalf("bad patch %s = %d %s", body, rec.Code, rec.Body)
		}
	}

	provider.info = domain.OnCallInfo{Assignee: "bob", Source: "override"}
	rec = c.do(http.MethodPost, "/api/v1/oncall/sync", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("sync = %d: %s", rec.Code, rec.Body)
	}
	var syncRes service.OnCallSyncResult
	c.decode(rec, &syncRes)
	if syncRes.Assignee != "bob" || syncRes.Updated != 1 || len(syncRes.UpdatedRefs) != 1 || syncRes.UpdatedRefs[0] != issue.Ref {
		t.Fatalf("sync result = %+v", syncRes)
	}

	provider.err = errors.New("provider down")
	if rec := c.do(http.MethodGet, "/api/v1/oncall", ""); rec.Code != http.StatusBadGateway {
		t.Fatalf("failing status = %d %s", rec.Code, rec.Body)
	}
	if rec := c.do(http.MethodPost, "/api/v1/oncall/sync", ""); rec.Code != http.StatusBadGateway {
		t.Fatalf("failing sync = %d %s", rec.Code, rec.Body)
	}
}
