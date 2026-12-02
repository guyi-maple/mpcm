CREATE TABLE project_meta
(
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
);
CREATE TABLE modules
(
    id              TEXT PRIMARY KEY,
    name            TEXT NOT NULL,
    definition_hash TEXT NOT NULL,
    indexed_at      TEXT NOT NULL
);
CREATE TABLE module_dependencies
(
    module_id     TEXT NOT NULL REFERENCES modules (id),
    dependency_id TEXT NOT NULL REFERENCES modules (id),
    PRIMARY KEY (module_id, dependency_id)
);
CREATE TABLE tasks
(
    id              TEXT PRIMARY KEY,
    module_id       TEXT NOT NULL REFERENCES modules (id),
    title           TEXT NOT NULL,
    priority        TEXT NOT NULL,
    definition_json TEXT NOT NULL,
    definition_hash TEXT NOT NULL
);
CREATE TABLE task_dependencies
(
    task_id       TEXT NOT NULL REFERENCES tasks (id),
    dependency_id TEXT NOT NULL REFERENCES tasks (id),
    PRIMARY KEY (task_id, dependency_id)
);
CREATE TABLE task_state
(
    task_id               TEXT PRIMARY KEY REFERENCES tasks (id),
    status                TEXT    NOT NULL,
    version               INTEGER NOT NULL,
    owner                 TEXT,
    lease_until           TEXT,
    reason                TEXT,
    updated_at            TEXT    NOT NULL,
    accepted_context_hash TEXT
);
CREATE TABLE task_events
(
    event_id    INTEGER PRIMARY KEY AUTOINCREMENT,
    task_id     TEXT    NOT NULL REFERENCES tasks (id),
    from_status TEXT,
    to_status   TEXT    NOT NULL,
    actor       TEXT    NOT NULL,
    reason      TEXT,
    version     INTEGER NOT NULL,
    occurred_at TEXT    NOT NULL
);
CREATE TABLE design_sections
(
    module_id        TEXT    NOT NULL REFERENCES modules (id),
    section_id       TEXT    NOT NULL,
    title            TEXT    NOT NULL,
    byte_start       INTEGER NOT NULL,
    byte_end         INTEGER NOT NULL,
    content_hash     TEXT    NOT NULL,
    estimated_tokens INTEGER NOT NULL,
    PRIMARY KEY (module_id, section_id)
);
CREATE TABLE task_design_refs
(
    task_id    TEXT    NOT NULL REFERENCES tasks (id),
    module_id  TEXT    NOT NULL,
    section_id TEXT    NOT NULL,
    resolved   INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (task_id, module_id, section_id)
);
CREATE TABLE handoffs
(
    task_id    TEXT PRIMARY KEY REFERENCES tasks (id),
    content    TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    owner      TEXT NOT NULL
);
CREATE TABLE file_index
(
    relative_path TEXT PRIMARY KEY,
    sha256        TEXT    NOT NULL,
    size          INTEGER NOT NULL,
    indexed_at    TEXT    NOT NULL
);
CREATE TABLE staged_task_dependencies
(
    task_id       TEXT NOT NULL REFERENCES tasks (id),
    dependency_id TEXT NOT NULL,
    PRIMARY KEY (task_id, dependency_id)
);
CREATE TABLE applied_operations
(
    id         TEXT PRIMARY KEY,
    applied_at TEXT NOT NULL
);
CREATE INDEX tasks_module_priority ON tasks (module_id, priority);
CREATE INDEX state_status_lease ON task_state (status, lease_until);
CREATE INDEX task_dependencies_reverse ON task_dependencies (dependency_id);
CREATE INDEX module_dependencies_reverse ON module_dependencies (dependency_id);
