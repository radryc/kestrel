PRAGMA foreign_keys = ON;

CREATE TABLE IF NOT EXISTS projects (
    id          TEXT PRIMARY KEY,
    key         TEXT NOT NULL UNIQUE,
    name        TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    created_by  TEXT NOT NULL,
    created_at  TEXT NOT NULL,
    updated_at  TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS project_members (
    project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    principal  TEXT NOT NULL,
    role       TEXT NOT NULL CHECK (role IN ('owner', 'maintainer', 'viewer')),
    created_at TEXT NOT NULL,
    PRIMARY KEY (project_id, principal)
);
CREATE INDEX IF NOT EXISTS project_members_principal
    ON project_members (principal, project_id);

-- Backfill owner memberships for projects created before membership existed.
INSERT OR IGNORE INTO project_members (project_id, principal, role, created_at)
SELECT id, created_by, 'owner', created_at FROM projects WHERE created_by <> '';

CREATE TABLE IF NOT EXISTS sequences (
    project_id TEXT NOT NULL,
    kind       TEXT NOT NULL,
    next       INTEGER NOT NULL,
    PRIMARY KEY (project_id, kind)
);

CREATE TABLE IF NOT EXISTS work_items (
    id          TEXT PRIMARY KEY,
    project_id  TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    kind        TEXT NOT NULL CHECK (kind IN ('issue', 'review')),
    issue_type  TEXT NOT NULL DEFAULT 'task',
    number      INTEGER NOT NULL,
    title       TEXT NOT NULL,
    body        TEXT NOT NULL DEFAULT '',
    state       TEXT NOT NULL,
    priority    TEXT NOT NULL DEFAULT 'medium',
    assignee    TEXT NOT NULL DEFAULT '',
    labels      TEXT NOT NULL DEFAULT '[]',
    review_kind TEXT NOT NULL DEFAULT '',
    subject_ref TEXT NOT NULL DEFAULT '',
    risk        TEXT NOT NULL DEFAULT '',
    decision    TEXT NOT NULL DEFAULT '',
    decided_by  TEXT NOT NULL DEFAULT '',
    decided_at  TEXT,
    created_by  TEXT NOT NULL,
    created_at  TEXT NOT NULL,
    updated_at  TEXT NOT NULL,
    UNIQUE (project_id, kind, number)
);

CREATE INDEX IF NOT EXISTS work_items_list
    ON work_items (kind, state, updated_at DESC);
CREATE INDEX IF NOT EXISTS work_items_project
    ON work_items (project_id, kind, number DESC);
CREATE INDEX IF NOT EXISTS work_items_assignee
    ON work_items (assignee, state, updated_at DESC);

CREATE TABLE IF NOT EXISTS comments (
    id           TEXT PRIMARY KEY,
    work_item_id TEXT NOT NULL REFERENCES work_items(id) ON DELETE CASCADE,
    author       TEXT NOT NULL,
    body         TEXT NOT NULL,
    anchor       TEXT NOT NULL DEFAULT '',
    created_at   TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS comments_item
    ON comments (work_item_id, created_at);

CREATE TABLE IF NOT EXISTS links (
    id           TEXT PRIMARY KEY,
    work_item_id TEXT NOT NULL REFERENCES work_items(id) ON DELETE CASCADE,
    kind         TEXT NOT NULL,
    ref          TEXT NOT NULL,
    label        TEXT NOT NULL DEFAULT '',
    created_by   TEXT NOT NULL,
    created_at   TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS links_item
    ON links (work_item_id, created_at);

CREATE TABLE IF NOT EXISTS events (
    id           TEXT PRIMARY KEY,
    work_item_id TEXT NOT NULL,
    type         TEXT NOT NULL,
    actor        TEXT NOT NULL,
    payload      TEXT NOT NULL DEFAULT '{}',
    created_at   TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS events_item
    ON events (work_item_id, created_at);
CREATE INDEX IF NOT EXISTS events_recent
    ON events (created_at DESC);

CREATE TABLE IF NOT EXISTS review_votes (
    review_id  TEXT NOT NULL REFERENCES work_items(id) ON DELETE CASCADE,
    principal  TEXT NOT NULL,
    decision   TEXT NOT NULL,
    comment    TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    PRIMARY KEY (review_id, principal)
);

CREATE TABLE IF NOT EXISTS review_checks (
    review_id  TEXT NOT NULL REFERENCES work_items(id) ON DELETE CASCADE,
    name       TEXT NOT NULL,
    status     TEXT NOT NULL,
    detail     TEXT NOT NULL DEFAULT '',
    updated_at TEXT NOT NULL,
    PRIMARY KEY (review_id, name)
);
CREATE INDEX IF NOT EXISTS review_checks_status
    ON review_checks (status, review_id);

CREATE TABLE IF NOT EXISTS watchers (
    work_item_id TEXT NOT NULL REFERENCES work_items(id) ON DELETE CASCADE,
    principal    TEXT NOT NULL,
    created_at   TEXT NOT NULL,
    PRIMARY KEY (work_item_id, principal)
);
