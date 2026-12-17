// Package service implements Kestrel's use cases. It is the only layer that
// writes events and mirrors state to the ledger.
package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"time"

	"github.com/radryc/kestrel/internal/domain"
	"github.com/radryc/kestrel/internal/ledger"
	"github.com/radryc/kestrel/internal/store"
)

// ErrValidation marks user-correctable input errors.
var ErrValidation = errors.New("validation")

// ErrConflict marks an operation that is illegal in the current state.
var ErrConflict = errors.New("conflict")

// ErrForbidden marks an authorization failure on a project or work item.
var ErrForbidden = errors.New("forbidden")

// ErrOnCallNotConfigured is returned when an on-call provider is not wired.
var ErrOnCallNotConfigured = errors.New("on-call provider is not configured")

// OnCallProvider resolves the current on-call principal from an external
// on-call system (FCB fcm-bridge, Doctor, or a test double).
type OnCallProvider interface {
	CurrentOnCall(ctx context.Context) (domain.OnCallInfo, error)
}

var projectKeyRE = regexp.MustCompile(`^[a-z][a-z0-9-]{1,15}$`)

// Service coordinates the store, timeline, and ledger.
type Service struct {
	store          store.Store
	ledger         ledger.Ledger
	ledgerRequired bool
	log            *slog.Logger
	now            func() time.Time
	oncall         OnCallProvider
	oncallLabel    string
}

func New(st store.Store, led ledger.Ledger, ledgerRequired bool, log *slog.Logger) *Service {
	if led == nil {
		led = ledger.Nop{}
	}
	if log == nil {
		log = slog.Default()
	}
	return &Service{
		store: st, ledger: led, ledgerRequired: ledgerRequired, log: log,
		now: time.Now, oncallLabel: "oncall",
	}
}

// ConfigureOnCall enables on-call auto-assignment. An empty label defaults to
// "oncall"; the labels "oncall" and "on-call" are always recognized.
func (s *Service) ConfigureOnCall(provider OnCallProvider, label string) {
	s.oncall = provider
	if trimmed := strings.ToLower(strings.TrimSpace(label)); trimmed != "" {
		s.oncallLabel = trimmed
	}
}

// OnCallConfigured reports whether an on-call provider is configured.
func (s *Service) OnCallConfigured() bool { return s != nil && s.oncall != nil }

// CurrentOnCall resolves the active on-call principal from the provider.
func (s *Service) CurrentOnCall(ctx context.Context) (domain.OnCallInfo, error) {
	if s.oncall == nil {
		return domain.OnCallInfo{}, ErrOnCallNotConfigured
	}
	return s.oncall.CurrentOnCall(ctx)
}

// OnCallSyncResult summarizes a reconciliation pass over on-call issues.
type OnCallSyncResult struct {
	Assignee    string   `json:"assignee"`
	Source      string   `json:"source,omitempty"`
	Considered  int      `json:"considered"`
	Updated     int      `json:"updated"`
	UpdatedRefs []string `json:"updatedRefs,omitempty"`
}

// SyncOnCallAssignments reassigns active issues labelled for on-call duty to
// the current on-caller. Closed/won't-fix/duplicate issues are left alone.
func (s *Service) SyncOnCallAssignments(ctx context.Context, actor string) (OnCallSyncResult, error) {
	return s.syncOnCallAssignments(ctx, actor, "", true)
}

// SyncOnCallAssignmentsFor reconciles only projects that the given principal
// may modify (or all projects for an admin principal).
func (s *Service) SyncOnCallAssignmentsFor(ctx context.Context, actor, principal string, admin bool) (OnCallSyncResult, error) {
	return s.syncOnCallAssignments(ctx, actor, principal, admin)
}

func (s *Service) syncOnCallAssignments(ctx context.Context, actor, principal string, admin bool) (OnCallSyncResult, error) {
	if s.oncall == nil {
		return OnCallSyncResult{}, ErrOnCallNotConfigured
	}
	info, err := s.oncall.CurrentOnCall(ctx)
	if err != nil {
		return OnCallSyncResult{}, err
	}
	assignee := strings.TrimSpace(info.Assignee)
	if assignee == "" {
		return OnCallSyncResult{}, invalid("on-call provider returned an empty assignee")
	}
	if strings.TrimSpace(actor) == "" {
		actor = "system:oncall"
	}
	items, err := s.store.ListWorkItems(ctx, store.WorkItemFilter{
		Kind:   domain.KindIssue,
		States: domain.ActiveIssueStates(),
		Limit:  500,
	})
	if err != nil {
		return OnCallSyncResult{}, err
	}
	result := OnCallSyncResult{Assignee: assignee, Source: info.Source}
	projects := map[string]domain.Project{}
	for _, item := range items {
		if !s.isOnCallIssue(item.Labels) {
			continue
		}
		project, ok := projects[item.ProjectKey]
		if !ok {
			project, err = s.store.GetProject(ctx, item.ProjectKey)
			if err != nil {
				return result, err
			}
			projects[item.ProjectKey] = project
		}
		if !admin {
			role, ok, err := s.ProjectRole(ctx, project, principal)
			if err != nil {
				return result, err
			}
			if !ok || !role.CanWrite() {
				continue
			}
		}
		result.Considered++
		if item.Assignee == assignee {
			continue
		}
		previous := item.Assignee
		item.Assignee = assignee
		item.UpdatedAt = s.now().UTC()
		if err := s.store.UpdateWorkItem(ctx, item); err != nil {
			return result, err
		}
		if err := s.record(ctx, s.event(item.ID, "issue.auto_assigned", actor, map[string]any{
			"assignee": assignee, "previous": previous, "source": info.Source,
		})); err != nil {
			return result, err
		}
		if err := s.mirror(ctx, project, item); err != nil {
			return result, err
		}
		result.Updated++
		result.UpdatedRefs = append(result.UpdatedRefs, item.Ref)
	}
	return result, nil
}

func (s *Service) isOnCallIssue(labels []string) bool {
	label := strings.ToLower(strings.TrimSpace(s.oncallLabel))
	if label == "" {
		label = "oncall"
	}
	for _, raw := range labels {
		l := strings.ToLower(strings.TrimSpace(raw))
		if l == label || l == "oncall" || l == "on-call" {
			return true
		}
	}
	return false
}

// WorkItemDetail is the full record returned by the detail endpoint.
type WorkItemDetail struct {
	Item     domain.WorkItem  `json:"item"`
	Comments []domain.Comment `json:"comments"`
	Links    []domain.Link    `json:"links"`
	Events   []domain.Event   `json:"events"`
}

// NewID returns a prefixed random identifier.
func NewID(prefix string) string {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%s_%d", prefix, time.Now().UnixNano())
	}
	return prefix + "_" + hex.EncodeToString(b)
}

// --- projects ---

func (s *Service) CreateProject(ctx context.Context, principal string, in domain.CreateProjectInput) (domain.Project, error) {
	key := strings.ToLower(strings.TrimSpace(in.Key))
	if !projectKeyRE.MatchString(key) {
		return domain.Project{}, invalid("key must match %s", projectKeyRE.String())
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return domain.Project{}, invalid("name is required")
	}
	now := s.now().UTC()
	p := domain.Project{
		ID:          NewID("prj"),
		Key:         key,
		Name:        name,
		Description: strings.TrimSpace(in.Description),
		CreatedBy:   principal,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := s.store.CreateProject(ctx, p); err != nil {
		if errors.Is(err, store.ErrConflict) {
			return domain.Project{}, ErrConflict
		}
		return domain.Project{}, err
	}
	return p, nil
}

func (s *Service) ListProjects(ctx context.Context) ([]domain.Project, error) {
	return s.store.ListProjects(ctx)
}

// ListProjectsFor returns only projects visible to the principal.
func (s *Service) ListProjectsFor(ctx context.Context, principal string, admin bool) ([]domain.Project, error) {
	return s.store.ListProjectsFor(ctx, principal, admin)
}

func (s *Service) GetProject(ctx context.Context, key string) (domain.Project, error) {
	return s.store.GetProject(ctx, strings.ToLower(strings.TrimSpace(key)))
}

// ProjectRole resolves a principal's effective role on a project. Project
// creators are always owners.
func (s *Service) ProjectRole(ctx context.Context, project domain.Project, principal string) (domain.ProjectRole, bool, error) {
	principal = strings.TrimSpace(principal)
	if principal == "" {
		return "", false, nil
	}
	if principal == strings.TrimSpace(project.CreatedBy) {
		return domain.RoleOwner, true, nil
	}
	m, err := s.store.GetProjectMember(ctx, project.ID, principal)
	if errors.Is(err, store.ErrNotFound) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	if !m.Role.Valid() {
		return "", false, nil
	}
	return m.Role, true, nil
}

// AuthorizeProject enforces owner/member access. Write operations require an
// owner or maintainer; viewers are read-only.
func (s *Service) AuthorizeProject(ctx context.Context, project domain.Project, principal string, write bool) error {
	role, ok, err := s.ProjectRole(ctx, project, principal)
	if err != nil {
		return err
	}
	if !ok {
		return ErrForbidden
	}
	if write && !role.CanWrite() {
		return ErrForbidden
	}
	return nil
}

// --- project members ---

func (s *Service) ListProjectMembers(ctx context.Context, projectKey, actor string, admin bool) ([]domain.ProjectMember, error) {
	project, err := s.GetProject(ctx, projectKey)
	if err != nil {
		return nil, err
	}
	if !admin {
		if err := s.AuthorizeProject(ctx, project, actor, false); err != nil {
			return nil, err
		}
	}
	members, err := s.store.ListProjectMembers(ctx, project.ID)
	if err != nil {
		return nil, err
	}
	if project.CreatedBy != "" {
		found := false
		for _, m := range members {
			if m.Principal == project.CreatedBy {
				found = true
				break
			}
		}
		if !found {
			members = append([]domain.ProjectMember{{
				ProjectID: project.ID,
				Principal: project.CreatedBy,
				Role:      domain.RoleOwner,
				CreatedAt: project.CreatedAt,
			}}, members...)
		}
	}
	return members, nil
}

func (s *Service) AddProjectMember(ctx context.Context, projectKey, actor, principal string, role domain.ProjectRole, admin bool) (domain.ProjectMember, error) {
	project, err := s.GetProject(ctx, projectKey)
	if err != nil {
		return domain.ProjectMember{}, err
	}
	if !admin {
		callerRole, ok, err := s.ProjectRole(ctx, project, actor)
		if err != nil {
			return domain.ProjectMember{}, err
		}
		if !ok || callerRole != domain.RoleOwner {
			return domain.ProjectMember{}, ErrForbidden
		}
	}
	principal = strings.TrimSpace(principal)
	if principal == "" {
		return domain.ProjectMember{}, invalid("principal is required")
	}
	if role == "" {
		role = domain.RoleViewer
	}
	role = domain.ProjectRole(strings.ToLower(strings.TrimSpace(string(role))))
	if !role.Valid() {
		return domain.ProjectMember{}, invalid("role must be one of owner, maintainer, viewer")
	}
	if principal == project.CreatedBy {
		if role != domain.RoleOwner {
			return domain.ProjectMember{}, invalid("project creator is always an owner")
		}
		return domain.ProjectMember{
			ProjectID: project.ID, Principal: principal, Role: domain.RoleOwner, CreatedAt: project.CreatedAt,
		}, nil
	}
	m := domain.ProjectMember{
		ProjectID: project.ID,
		Principal: principal,
		Role:      role,
		CreatedAt: s.now().UTC(),
	}
	if err := s.store.AddProjectMember(ctx, m); err != nil {
		return domain.ProjectMember{}, err
	}
	return m, nil
}

func (s *Service) RemoveProjectMember(ctx context.Context, projectKey, actor, principal string, admin bool) error {
	project, err := s.GetProject(ctx, projectKey)
	if err != nil {
		return err
	}
	if !admin {
		callerRole, ok, err := s.ProjectRole(ctx, project, actor)
		if err != nil {
			return err
		}
		if !ok || callerRole != domain.RoleOwner {
			return ErrForbidden
		}
	}
	principal = strings.TrimSpace(principal)
	if principal == "" {
		return invalid("principal is required")
	}
	if principal == project.CreatedBy {
		return fmt.Errorf("%w: project creator cannot be removed", ErrConflict)
	}
	if err := s.store.RemoveProjectMember(ctx, project.ID, principal); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return store.ErrNotFound
		}
		return err
	}
	return nil
}

// --- work items ---

func (s *Service) CreateIssue(ctx context.Context, principal, projectKey string, in domain.CreateWorkItemInput) (domain.WorkItem, error) {
	project, err := s.GetProject(ctx, projectKey)
	if err != nil {
		return domain.WorkItem{}, err
	}
	title := strings.TrimSpace(in.Title)
	if title == "" {
		return domain.WorkItem{}, invalid("title is required")
	}
	priority := in.Priority
	if priority == "" {
		priority = domain.PriorityMedium
	}
	if !priority.Valid() {
		return domain.WorkItem{}, invalid("priority %q is not valid", priority)
	}
	issueType := domain.IssueType(strings.ToLower(strings.TrimSpace(in.IssueType)))
	if issueType == "" {
		issueType = domain.IssueTypeTask
	}
	if !issueType.Valid() {
		return domain.WorkItem{}, invalid("issueType must be one of bug, feature, task, chore")
	}
	labels := normalizeLabels(in.Labels)
	assignee := strings.TrimSpace(in.Assignee)
	if assignee == "" && s.oncall != nil && s.isOnCallIssue(labels) {
		if info, err := s.CurrentOnCall(ctx); err != nil {
			s.log.Warn("on-call auto-assign failed", "error", err)
		} else if resolved := strings.TrimSpace(info.Assignee); resolved != "" {
			assignee = resolved
		}
	}

	now := s.now().UTC()
	item := domain.WorkItem{
		ID:         NewID("wi"),
		ProjectID:  project.ID,
		Kind:       domain.KindIssue,
		IssueType:  string(issueType),
		Title:      title,
		Body:       strings.TrimSpace(in.Body),
		State:      domain.StateOpen,
		Priority:   priority,
		Assignee:   assignee,
		Labels:     labels,
		CreatedBy:  principal,
		CreatedAt:  now,
		UpdatedAt:  now,
		ProjectKey: project.Key,
	}
	if err := s.store.CreateWorkItem(ctx, &item); err != nil {
		return domain.WorkItem{}, err
	}
	if err := s.record(ctx, s.event(item.ID, "issue.created", principal, map[string]any{
		"ref": item.Ref, "issueType": item.IssueType, "assignee": item.Assignee,
	})); err != nil {
		return domain.WorkItem{}, err
	}
	if err := s.mirror(ctx, project, item); err != nil {
		return domain.WorkItem{}, err
	}
	return item, nil
}

func (s *Service) CreateReview(ctx context.Context, principal, projectKey string, in domain.CreateWorkItemInput) (domain.WorkItem, error) {
	project, err := s.GetProject(ctx, projectKey)
	if err != nil {
		return domain.WorkItem{}, err
	}
	title := strings.TrimSpace(in.Title)
	if title == "" {
		return domain.WorkItem{}, invalid("title is required")
	}
	kind := domain.ReviewKind(strings.ToLower(strings.TrimSpace(in.ReviewKind)))
	if !kind.Valid() {
		return domain.WorkItem{}, invalid("reviewKind must be one of code, deploy, incident, design")
	}
	priority := in.Priority
	if priority == "" {
		priority = domain.PriorityMedium
	}
	if !priority.Valid() {
		return domain.WorkItem{}, invalid("priority %q is not valid", priority)
	}
	risk := strings.ToLower(strings.TrimSpace(in.Risk))
	if risk != "" && risk != "low" && risk != "medium" && risk != "high" {
		return domain.WorkItem{}, invalid("risk must be low, medium, or high")
	}

	now := s.now().UTC()
	item := domain.WorkItem{
		ID:         NewID("wi"),
		ProjectID:  project.ID,
		Kind:       domain.KindReview,
		Title:      title,
		Body:       strings.TrimSpace(in.Body),
		State:      domain.StateOpen,
		Priority:   priority,
		Assignee:   strings.TrimSpace(in.Assignee),
		Labels:     normalizeLabels(in.Labels),
		ReviewKind: string(kind),
		SubjectRef: strings.TrimSpace(in.SubjectRef),
		Risk:       risk,
		CreatedBy:  principal,
		CreatedAt:  now,
		UpdatedAt:  now,
		ProjectKey: project.Key,
	}
	if err := s.store.CreateWorkItem(ctx, &item); err != nil {
		return domain.WorkItem{}, err
	}
	if err := s.record(ctx, s.event(item.ID, "review.created", principal, map[string]any{
		"ref": item.Ref, "reviewKind": item.ReviewKind, "subjectRef": item.SubjectRef,
	})); err != nil {
		return domain.WorkItem{}, err
	}
	if err := s.mirror(ctx, project, item); err != nil {
		return domain.WorkItem{}, err
	}
	return item, nil
}

func (s *Service) GetWorkItem(ctx context.Context, idOrRef string) (domain.WorkItem, error) {
	return s.store.GetWorkItemByRef(ctx, strings.TrimSpace(idOrRef))
}

func (s *Service) Detail(ctx context.Context, idOrRef string) (WorkItemDetail, error) {
	item, err := s.GetWorkItem(ctx, idOrRef)
	if err != nil {
		return WorkItemDetail{}, err
	}
	comments, err := s.store.ListComments(ctx, item.ID)
	if err != nil {
		return WorkItemDetail{}, err
	}
	links, err := s.store.ListLinks(ctx, item.ID)
	if err != nil {
		return WorkItemDetail{}, err
	}
	events, err := s.store.ListEvents(ctx, item.ID, 200)
	if err != nil {
		return WorkItemDetail{}, err
	}
	return WorkItemDetail{Item: item, Comments: comments, Links: links, Events: events}, nil
}

func (s *Service) ListIssues(ctx context.Context, filter store.WorkItemFilter) ([]domain.WorkItem, error) {
	filter.Kind = domain.KindIssue
	return s.store.ListWorkItems(ctx, filter)
}

func (s *Service) ListReviews(ctx context.Context, filter store.WorkItemFilter) ([]domain.WorkItem, error) {
	filter.Kind = domain.KindReview
	return s.store.ListWorkItems(ctx, filter)
}

func (s *Service) UpdateIssue(ctx context.Context, principal, idOrRef string, in domain.UpdateWorkItemInput) (domain.WorkItem, error) {
	return s.update(ctx, principal, idOrRef, in, domain.KindIssue)
}

func (s *Service) UpdateReview(ctx context.Context, principal, idOrRef string, in domain.UpdateWorkItemInput) (domain.WorkItem, error) {
	return s.update(ctx, principal, idOrRef, in, domain.KindReview)
}

func (s *Service) update(ctx context.Context, principal, idOrRef string, in domain.UpdateWorkItemInput, kind domain.Kind) (domain.WorkItem, error) {
	item, err := s.GetWorkItem(ctx, idOrRef)
	if err != nil {
		return domain.WorkItem{}, err
	}
	if item.Kind != kind {
		return domain.WorkItem{}, invalid("work item %s is not a %s", item.Ref, kind)
	}

	changed := map[string]any{}
	if in.Title != nil {
		title := strings.TrimSpace(*in.Title)
		if title == "" {
			return domain.WorkItem{}, invalid("title cannot be empty")
		}
		item.Title = title
		changed["title"] = true
	}
	if in.Body != nil {
		item.Body = strings.TrimSpace(*in.Body)
		changed["body"] = true
	}
	if in.State != nil {
		if kind == domain.KindReview {
			return domain.WorkItem{}, invalid("review state must be changed through the decision endpoint")
		}
		state := *in.State
		if !state.ValidIssue() {
			return domain.WorkItem{}, invalid("issue state must be one of open, in_progress, in_review, blocked, closed, wont_fix, duplicate")
		}
		item.State = state
		changed["state"] = string(state)
	}
	if in.Priority != nil {
		if !in.Priority.Valid() {
			return domain.WorkItem{}, invalid("priority %q is not valid", *in.Priority)
		}
		item.Priority = *in.Priority
		changed["priority"] = string(*in.Priority)
	}
	if in.Assignee != nil {
		item.Assignee = strings.TrimSpace(*in.Assignee)
		changed["assignee"] = item.Assignee
	}
	if in.Labels != nil {
		item.Labels = normalizeLabels(*in.Labels)
		changed["labels"] = item.Labels
	}
	if in.IssueType != nil {
		if kind != domain.KindIssue {
			return domain.WorkItem{}, invalid("issueType only applies to issues")
		}
		issueType := domain.IssueType(strings.ToLower(strings.TrimSpace(string(*in.IssueType))))
		if !issueType.Valid() {
			return domain.WorkItem{}, invalid("issueType must be one of bug, feature, task, chore")
		}
		item.IssueType = string(issueType)
		changed["issueType"] = item.IssueType
	}
	if len(changed) == 0 {
		return item, nil
	}
	item.UpdatedAt = s.now().UTC()
	if err := s.store.UpdateWorkItem(ctx, item); err != nil {
		return domain.WorkItem{}, err
	}

	eventType := "issue.updated"
	if kind == domain.KindReview {
		eventType = "review.updated"
	}
	if err := s.record(ctx, s.event(item.ID, eventType, principal, changed)); err != nil {
		return domain.WorkItem{}, err
	}
	project, err := s.store.GetProject(ctx, item.ProjectKey)
	if err != nil {
		return domain.WorkItem{}, err
	}
	if err := s.mirror(ctx, project, item); err != nil {
		return domain.WorkItem{}, err
	}
	return item, nil
}

// --- comments and links ---

func (s *Service) AddComment(ctx context.Context, principal, idOrRef string, in domain.AddCommentInput) (domain.Comment, error) {
	item, err := s.GetWorkItem(ctx, idOrRef)
	if err != nil {
		return domain.Comment{}, err
	}
	body := strings.TrimSpace(in.Body)
	if body == "" {
		return domain.Comment{}, invalid("body is required")
	}
	if len(body) > 64*1024 {
		return domain.Comment{}, invalid("body is too large")
	}
	c := domain.Comment{
		ID:         NewID("cmt"),
		WorkItemID: item.ID,
		Author:     principal,
		Body:       body,
		Anchor:     strings.TrimSpace(in.Anchor),
		CreatedAt:  s.now().UTC(),
	}
	if err := s.store.AddComment(ctx, c); err != nil {
		return domain.Comment{}, err
	}
	if err := s.record(ctx, s.event(item.ID, "comment.created", principal, map[string]any{
		"commentId": c.ID, "anchor": c.Anchor,
	})); err != nil {
		return domain.Comment{}, err
	}
	project, err := s.store.GetProject(ctx, item.ProjectKey)
	if err == nil {
		if err := s.mirror(ctx, project, item); err != nil {
			return domain.Comment{}, err
		}
	}
	return c, nil
}

func (s *Service) AddLink(ctx context.Context, principal, idOrRef string, in domain.AddLinkInput) (domain.Link, error) {
	item, err := s.GetWorkItem(ctx, idOrRef)
	if err != nil {
		return domain.Link{}, err
	}
	kind := domain.LinkKind(strings.ToLower(strings.TrimSpace(string(in.Kind))))
	if !kind.Valid() {
		return domain.Link{}, invalid("link kind is not valid")
	}
	ref := strings.TrimSpace(in.Ref)
	if ref == "" {
		return domain.Link{}, invalid("ref is required")
	}
	if len(ref) > 2048 {
		return domain.Link{}, invalid("ref is too long")
	}
	label := strings.TrimSpace(in.Label)
	if len(label) > 200 {
		return domain.Link{}, invalid("label is too long")
	}
	l := domain.Link{
		ID:         NewID("lnk"),
		WorkItemID: item.ID,
		Kind:       kind,
		Ref:        ref,
		Label:      label,
		CreatedBy:  principal,
		CreatedAt:  s.now().UTC(),
	}
	if err := s.store.AddLink(ctx, l); err != nil {
		return domain.Link{}, err
	}
	if err := s.record(ctx, s.event(item.ID, "link.created", principal, map[string]any{
		"linkId": l.ID, "kind": string(l.Kind), "ref": l.Ref,
	})); err != nil {
		return domain.Link{}, err
	}
	project, err := s.store.GetProject(ctx, item.ProjectKey)
	if err == nil {
		if err := s.mirror(ctx, project, item); err != nil {
			return domain.Link{}, err
		}
	}
	return l, nil
}

func (s *Service) ListComments(ctx context.Context, idOrRef string) ([]domain.Comment, error) {
	item, err := s.GetWorkItem(ctx, idOrRef)
	if err != nil {
		return nil, err
	}
	return s.store.ListComments(ctx, item.ID)
}

func (s *Service) ListLinks(ctx context.Context, idOrRef string) ([]domain.Link, error) {
	item, err := s.GetWorkItem(ctx, idOrRef)
	if err != nil {
		return nil, err
	}
	return s.store.ListLinks(ctx, item.ID)
}

func (s *Service) ListEvents(ctx context.Context, idOrRef string) ([]domain.Event, error) {
	item, err := s.GetWorkItem(ctx, idOrRef)
	if err != nil {
		return nil, err
	}
	return s.store.ListEvents(ctx, item.ID, 200)
}

// --- reviews ---

func (s *Service) DecideReview(ctx context.Context, principal, idOrRef string, in domain.DecisionInput) (domain.WorkItem, error) {
	item, err := s.GetWorkItem(ctx, idOrRef)
	if err != nil {
		return domain.WorkItem{}, err
	}
	if item.Kind != domain.KindReview {
		return domain.WorkItem{}, invalid("work item %s is not a review", item.Ref)
	}
	if item.State != domain.StateOpen {
		return domain.WorkItem{}, fmt.Errorf("%w: review %s is already %s", ErrConflict, item.Ref, item.State)
	}
	decision := domain.VoteDecision(strings.ToLower(strings.TrimSpace(string(in.Decision))))
	if !decision.Valid() {
		return domain.WorkItem{}, invalid("decision must be approve, reject, or request_changes")
	}
	comment := strings.TrimSpace(in.Comment)
	if len(comment) > 16*1024 {
		return domain.WorkItem{}, invalid("comment is too large")
	}

	now := s.now().UTC()
	if err := s.store.UpsertVote(ctx, domain.Vote{
		ReviewID: item.ID, Principal: principal, Decision: decision,
		Comment: comment, CreatedAt: now,
	}); err != nil {
		return domain.WorkItem{}, err
	}

	switch decision {
	case domain.VoteApprove:
		item.State = domain.StateApproved
	case domain.VoteReject:
		item.State = domain.StateRejected
	case domain.VoteRequestChanges:
		item.State = domain.StateOpen
	}
	item.Decision = string(decision)
	item.DecidedBy = principal
	item.DecidedAt = &now
	item.UpdatedAt = now
	if err := s.store.UpdateWorkItem(ctx, item); err != nil {
		return domain.WorkItem{}, err
	}

	if err := s.record(ctx, s.event(item.ID, "review.decision", principal, map[string]any{
		"decision": string(decision), "comment": comment,
	})); err != nil {
		return domain.WorkItem{}, err
	}
	project, err := s.store.GetProject(ctx, item.ProjectKey)
	if err != nil {
		return domain.WorkItem{}, err
	}
	if err := s.mirror(ctx, project, item); err != nil {
		return domain.WorkItem{}, err
	}
	return s.GetWorkItem(ctx, item.ID)
}

func (s *Service) UpsertCheck(ctx context.Context, principal, idOrRef string, in domain.UpsertCheckInput) (domain.Check, error) {
	item, err := s.GetWorkItem(ctx, idOrRef)
	if err != nil {
		return domain.Check{}, err
	}
	if item.Kind != domain.KindReview {
		return domain.Check{}, invalid("work item %s is not a review", item.Ref)
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return domain.Check{}, invalid("name is required")
	}
	if len(name) > 200 {
		return domain.Check{}, invalid("name is too long")
	}
	status := domain.CheckStatus(strings.ToLower(strings.TrimSpace(string(in.Status))))
	if !status.Valid() {
		return domain.Check{}, invalid("status must be pending, passing, failing, or neutral")
	}
	c := domain.Check{
		ReviewID: item.ID, Name: name, Status: status,
		Detail: strings.TrimSpace(in.Detail), UpdatedAt: s.now().UTC(),
	}
	if err := s.store.UpsertCheck(ctx, c); err != nil {
		return domain.Check{}, err
	}
	if err := s.record(ctx, s.event(item.ID, "review.check", principal, map[string]any{
		"name": c.Name, "status": string(c.Status),
	})); err != nil {
		return domain.Check{}, err
	}
	project, err := s.store.GetProject(ctx, item.ProjectKey)
	if err == nil {
		if err := s.mirror(ctx, project, item); err != nil {
			return domain.Check{}, err
		}
	}
	return c, nil
}

func (s *Service) ListChecks(ctx context.Context, idOrRef string) ([]domain.Check, error) {
	item, err := s.GetWorkItem(ctx, idOrRef)
	if err != nil {
		return nil, err
	}
	if item.Kind != domain.KindReview {
		return nil, invalid("work item %s is not a review", item.Ref)
	}
	return s.store.ListChecks(ctx, item.ID)
}

func (s *Service) ListVotes(ctx context.Context, idOrRef string) ([]domain.Vote, error) {
	item, err := s.GetWorkItem(ctx, idOrRef)
	if err != nil {
		return nil, err
	}
	if item.Kind != domain.KindReview {
		return nil, invalid("work item %s is not a review", item.Ref)
	}
	return s.store.ListVotes(ctx, item.ID)
}

// --- inbox / events ---

func (s *Service) Inbox(ctx context.Context, principal string) (domain.Inbox, error) {
	return s.store.Inbox(ctx, principal)
}

func (s *Service) InboxFor(ctx context.Context, principal string, admin bool) (domain.Inbox, error) {
	return s.store.InboxFor(ctx, principal, admin)
}

func (s *Service) RecentEvents(ctx context.Context, limit int) ([]domain.Event, error) {
	return s.store.RecentEvents(ctx, limit)
}

func (s *Service) RecentEventsFor(ctx context.Context, principal string, admin bool, limit int) ([]domain.Event, error) {
	return s.store.RecentEventsFor(ctx, principal, admin, limit)
}

// --- internals ---

func (s *Service) event(workItemID, eventType, actor string, payload any) domain.Event {
	raw, _ := json.Marshal(payload)
	return domain.Event{
		ID:         NewID("evt"),
		WorkItemID: workItemID,
		Type:       eventType,
		Actor:      actor,
		Payload:    raw,
		CreatedAt:  s.now().UTC(),
	}
}

func (s *Service) record(ctx context.Context, event domain.Event) error {
	if err := s.store.AddEvent(ctx, event); err != nil {
		return err
	}
	if err := s.ledger.Append(ctx, event); err != nil {
		if s.ledgerRequired {
			return fmt.Errorf("ledger append: %w", err)
		}
		s.log.Warn("ledger append failed", "event", event.ID, "error", err)
	}
	return nil
}

func (s *Service) mirror(ctx context.Context, project domain.Project, item domain.WorkItem) error {
	comments, _ := s.store.ListComments(ctx, item.ID)
	links, _ := s.store.ListLinks(ctx, item.ID)
	if err := s.ledger.MirrorWorkItem(ctx, project, item, comments, links); err != nil {
		if s.ledgerRequired {
			return fmt.Errorf("ledger mirror: %w", err)
		}
		s.log.Warn("ledger mirror failed", "item", item.ID, "error", err)
	}
	return nil
}

func normalizeLabels(in []string) []string {
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, raw := range in {
		label := strings.ToLower(strings.TrimSpace(raw))
		if label == "" {
			continue
		}
		if len(label) > 40 {
			label = label[:40]
		}
		if _, ok := seen[label]; ok {
			continue
		}
		seen[label] = struct{}{}
		out = append(out, label)
		if len(out) == 20 {
			break
		}
	}
	return out
}

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrValidation, fmt.Sprintf(format, args...))
}
