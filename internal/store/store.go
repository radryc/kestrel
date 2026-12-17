// Package store defines Kestrel's persistence contract.
package store

import (
	"context"
	"errors"

	"github.com/radryc/kestrel/internal/domain"
)

var (
	ErrNotFound = errors.New("not found")
	ErrConflict = errors.New("conflict")
)

// WorkItemFilter narrows a work-item list query. Zero values mean "any".
type WorkItemFilter struct {
	ProjectKey string
	Kind       domain.Kind
	States     []domain.State
	ReviewKind domain.ReviewKind
	Assignee   string
	Limit      int
	// VisibleTo, when non-empty, restricts results to work items in projects
	// owned by or shared with that principal.
	VisibleTo string
}

// Store is the live source of truth. SQLite implements it today; Postgres is a
// roadmap adapter.
type Store interface {
	Close() error

	CreateProject(ctx context.Context, p domain.Project) error
	GetProject(ctx context.Context, key string) (domain.Project, error)
	ListProjects(ctx context.Context) ([]domain.Project, error)
	ListProjectsFor(ctx context.Context, principal string, admin bool) ([]domain.Project, error)

	GetProjectMember(ctx context.Context, projectID, principal string) (domain.ProjectMember, error)
	ListProjectMembers(ctx context.Context, projectID string) ([]domain.ProjectMember, error)
	AddProjectMember(ctx context.Context, m domain.ProjectMember) error
	RemoveProjectMember(ctx context.Context, projectID, principal string) error

	// CreateWorkItem allocates the next per-project/per-kind number, fills in
	// Number and Ref, and inserts the item.
	CreateWorkItem(ctx context.Context, item *domain.WorkItem) error
	GetWorkItem(ctx context.Context, id string) (domain.WorkItem, error)
	GetWorkItemByRef(ctx context.Context, ref string) (domain.WorkItem, error)
	ListWorkItems(ctx context.Context, filter WorkItemFilter) ([]domain.WorkItem, error)
	UpdateWorkItem(ctx context.Context, item domain.WorkItem) error

	AddComment(ctx context.Context, c domain.Comment) error
	ListComments(ctx context.Context, workItemID string) ([]domain.Comment, error)

	AddLink(ctx context.Context, l domain.Link) error
	ListLinks(ctx context.Context, workItemID string) ([]domain.Link, error)

	AddEvent(ctx context.Context, e domain.Event) error
	ListEvents(ctx context.Context, workItemID string, limit int) ([]domain.Event, error)
	RecentEvents(ctx context.Context, limit int) ([]domain.Event, error)
	RecentEventsFor(ctx context.Context, principal string, admin bool, limit int) ([]domain.Event, error)

	UpsertVote(ctx context.Context, v domain.Vote) error
	ListVotes(ctx context.Context, reviewID string) ([]domain.Vote, error)

	UpsertCheck(ctx context.Context, c domain.Check) error
	ListChecks(ctx context.Context, reviewID string) ([]domain.Check, error)

	Inbox(ctx context.Context, principal string) (domain.Inbox, error)
	InboxFor(ctx context.Context, principal string, admin bool) (domain.Inbox, error)
}
