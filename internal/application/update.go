package application

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"mpcm/internal/domain"
	"mpcm/internal/repository"
)

type UpdateRequest struct {
	ID       string
	Module   string
	Status   string
	Version  int
	Actor    string
	Reason   string
	Evidence []byte
}

// UpdateTasks 在单个事务中检查并应用全部状态变更；任一失败全部回滚。
func UpdateTasks(ctx context.Context, root string, updates []UpdateRequest) ([]TaskChange, error) {
	if len(updates) == 0 {
		return nil, fmt.Errorf("no updates")
	}
	seen := map[string]bool{}
	for _, u := range updates {
		if u.ID == "" || u.Version < 1 || strings.TrimSpace(u.Actor) == "" || seen[u.ID] {
			return nil, fmt.Errorf("invalid or duplicate update")
		}
		seen[u.ID] = true
	}
	session, err := repository.OpenSession(ctx, root, handlers())
	if err != nil {
		return nil, err
	}
	defer session.Close()
	if err = checkFiles(ctx, root, session.DB); err != nil {
		return nil, err
	}
	tx, err := session.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	final := map[string]string{}
	for _, u := range updates {
		final[u.ID] = u.Status
	}
	out := make([]TaskChange, 0, len(updates))
	for _, u := range updates {
		change, e := updateTask(ctx, tx, u, final)
		if e != nil {
			return nil, e
		}
		out = append(out, change)
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return out, nil
}
func updateTask(ctx context.Context, tx *sql.Tx, u UpdateRequest, final map[string]string) (TaskChange, error) {
	var out TaskChange
	var status, owner, lease, accepted, definition, module string
	var version int
	err := tx.QueryRowContext(ctx, `SELECT s.status,s.version,COALESCE(s.owner,''),COALESCE(s.lease_until,''),COALESCE(s.accepted_context_hash,''),t.definition_json,t.module_id FROM task_state s JOIN tasks t ON t.id=s.task_id WHERE s.task_id=?`, u.ID).Scan(&status, &version, &owner, &lease, &accepted, &definition, &module)
	if err != nil {
		return out, err
	}
	if u.Module != "" && u.Module != module {
		return out, fmt.Errorf("task %s does not belong to module %s", u.ID, u.Module)
	}
	if version != u.Version {
		return out, &VersionConflict{Current: version}
	}
	valid := status == "running" && (u.Status == "review" || u.Status == "blocked" || u.Status == "failed" || u.Status == "pending") || status == "review" && (u.Status == "running" || u.Status == "completed") || (status == "blocked" || status == "failed" || status == "completed") && u.Status == "pending"
	if !valid {
		return out, ErrInvalidTransition
	}
	if (u.Status == "blocked" || u.Status == "failed" || status == "completed") && strings.TrimSpace(u.Reason) == "" {
		return out, fmt.Errorf("reason required")
	}
	if status == "running" {
		expiry, e := time.Parse(time.RFC3339Nano, lease)
		if owner != u.Actor || e != nil || !expiry.After(time.Now()) {
			return out, ErrLeaseConflict
		}
	}
	if status == "completed" {
		rows, e := tx.QueryContext(ctx, `WITH RECURSIVE downstream(id) AS (SELECT task_id FROM task_dependencies WHERE dependency_id=? UNION SELECT d.task_id FROM task_dependencies d JOIN downstream x ON d.dependency_id=x.id) SELECT downstream.id,s.status FROM downstream JOIN task_state s ON s.task_id=downstream.id`, u.ID)
		if e != nil {
			return out, e
		}
		for rows.Next() {
			var id, state string
			if e = rows.Scan(&id, &state); e != nil {
				rows.Close()
				return out, e
			}
			if next, ok := final[id]; ok {
				state = next
			}
			if state == "running" || state == "review" || state == "completed" {
				rows.Close()
				return out, ErrNotReady
			}
		}
		e = rows.Err()
		rows.Close()
		if e != nil {
			return out, e
		}
	}
	var task domain.Task
	if err = json.Unmarshal([]byte(definition), &task); err != nil {
		return out, err
	}
	if u.Status == "review" {
		current, e := taskContextHash(ctx, tx, u.ID)
		if e != nil {
			return out, e
		}
		if current != accepted {
			return out, ErrConflict
		}
		evidence, e := parseEvidence(u.Evidence, task, accepted)
		if e != nil {
			return out, e
		}
		b, e := json.Marshal(evidence)
		if e != nil {
			return out, e
		}
		if _, e = tx.ExecContext(ctx, `INSERT INTO task_evidence VALUES(?,?,?) ON CONFLICT(task_id) DO UPDATE SET evidence_json=excluded.evidence_json,updated_at=excluded.updated_at`, u.ID, string(b), nowUTC()); e != nil {
			return out, e
		}
	}
	if u.Status == "completed" {
		rows, e := tx.QueryContext(ctx, `SELECT d.dependency_id,s.status FROM task_dependencies d JOIN task_state s ON s.task_id=d.dependency_id WHERE d.task_id=?`, u.ID)
		if e != nil {
			return out, e
		}
		for rows.Next() {
			var id, state string
			if e = rows.Scan(&id, &state); e != nil {
				rows.Close()
				return out, e
			}
			if next, ok := final[id]; ok {
				state = next
			}
			if state != "completed" {
				rows.Close()
				return out, ErrNotReady
			}
		}
		e = rows.Err()
		rows.Close()
		if e != nil {
			return out, e
		}
		current, e := taskContextHash(ctx, tx, u.ID)
		if e != nil {
			return out, e
		}
		if current != accepted {
			return out, ErrConflict
		}
		var raw string
		if err = tx.QueryRowContext(ctx, `SELECT evidence_json FROM task_evidence WHERE task_id=?`, u.ID).Scan(&raw); err != nil {
			return out, err
		}
		var evidence Evidence
		if err = json.Unmarshal([]byte(raw), &evidence); err != nil {
			return out, err
		}
		if !evidencePassed(evidence) {
			return out, ErrNotReady
		}
	}
	clear := u.Status != "running" && u.Status != "review"
	// review 表示等待验收；明确返工时重新建立租约，避免旧租约到期后卡死。
	if status == "review" && u.Status == "running" {
		owner = u.Actor
		lease = time.Now().UTC().Add(30 * time.Minute).Format(time.RFC3339Nano)
	}
	res, err := tx.ExecContext(ctx, `UPDATE task_state SET status=?,version=version+1,reason=?,owner=CASE WHEN ? THEN NULL ELSE ? END,lease_until=CASE WHEN ? THEN NULL ELSE ? END,updated_at=? WHERE task_id=? AND version=?`, u.Status, u.Reason, clear, owner, clear, lease, nowUTC(), u.ID, version)
	if err != nil {
		return out, err
	}
	n, _ := res.RowsAffected()
	if n != 1 {
		return out, ErrConflict
	}
	if err = insertEvent(ctx, tx, u.ID, status, u.Status, u.Actor, u.Reason, version+1); err != nil {
		return out, err
	}
	return TaskChange{ID: u.ID, Status: u.Status, Version: version + 1}, nil
}
