CREATE TABLE task_evidence (
    task_id TEXT PRIMARY KEY REFERENCES tasks(id),
    evidence_json TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
