package application

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"mpcm/internal/repository"
)

var ErrNotReady = errors.New("task is not ready")
var ErrLeaseConflict = errors.New("task lease conflict")
var ErrInvalidTransition = errors.New("invalid task transition")

// VersionConflict 提供实际版本，供调用方重新读取而不是强制覆盖。
type VersionConflict struct{ Current int }

func (e *VersionConflict) Error() string { return "task version has changed" }
func (e *VersionConflict) Unwrap() error { return ErrConflict }

type TaskChange struct {
	ID          string `json:"id"`
	Status      string `json:"status"`
	Version     int    `json:"version"`
	LeaseUntil  string `json:"leaseUntil,omitempty"`
	ContextHash string `json:"contextHash,omitempty"`
}

func validLease(d time.Duration) bool { return d > 0 && d <= 24*time.Hour }
func nowUTC() string                  { return time.Now().UTC().Format(time.RFC3339Nano) }
func insertEvent(ctx context.Context, tx *sql.Tx, id, from, to, actor, reason string, version int) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO task_events(task_id,from_status,to_status,actor,reason,version,occurred_at) VALUES(?,?,?,?,?,?,?)`, id, from, to, actor, reason, version, nowUTC())
	return err
}

// Claim 只领取满足依赖和设计引用的 pending 任务，状态和事件同事务提交。
func Claim(ctx context.Context, root, id, actor string, lease time.Duration) (TaskChange, error) {
	var result TaskChange
	if strings.TrimSpace(actor) == "" || !validLease(lease) {
		return result, fmt.Errorf("invalid actor or lease")
	}
	s, err := repository.OpenSession(ctx, root, handlers())
	if err != nil {
		return result, err
	}
	defer s.Close()
	if err = checkFiles(ctx, root, s.DB); err != nil {
		return result, err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return result, err
	}
	defer tx.Rollback()
	var status string
	var version int
	var ready bool
	err = tx.QueryRowContext(ctx, `SELECT s.status,s.version,(`+readySQL+`) FROM tasks t JOIN task_state s ON s.task_id=t.id WHERE t.id=?`, id).Scan(&status, &version, &ready)
	if err != nil {
		return result, err
	}
	if status != "pending" {
		return result, ErrLeaseConflict
	}
	if !ready {
		return result, ErrNotReady
	}
	contextHash, err := taskContextHash(ctx, tx, id)
	if err != nil {
		return result, err
	}
	until := time.Now().UTC().Add(lease).Format(time.RFC3339Nano)
	res, err := tx.ExecContext(ctx, `UPDATE task_state SET status='running',version=version+1,owner=?,lease_until=?,reason=NULL,accepted_context_hash=?,updated_at=? WHERE task_id=? AND version=? AND status='pending' AND (lease_until IS NULL OR lease_until<=?)`, actor, until, contextHash, nowUTC(), id, version, nowUTC())
	if err != nil {
		return result, err
	}
	n, _ := res.RowsAffected()
	if n != 1 {
		return result, ErrLeaseConflict
	}
	if err = insertEvent(ctx, tx, id, status, "running", actor, "", version+1); err != nil {
		return result, err
	}
	if err = tx.Commit(); err != nil {
		return result, err
	}
	return TaskChange{ID: id, Status: "running", Version: version + 1, LeaseUntil: until, ContextHash: contextHash}, nil
}

// Renew 仅允许租约仍有效的持有人使用期望版本续租。
func Renew(ctx context.Context, root, id, actor string, version int, lease time.Duration) (TaskChange, error) {
	var out TaskChange
	if strings.TrimSpace(actor) == "" || version < 1 || !validLease(lease) {
		return out, fmt.Errorf("invalid actor, version or lease")
	}
	s, err := repository.OpenSession(ctx, root, handlers())
	if err != nil {
		return out, err
	}
	defer s.Close()
	if err = checkFiles(ctx, root, s.DB); err != nil {
		return out, err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	var status, owner, until string
	var current int
	err = tx.QueryRowContext(ctx, `SELECT status,version,COALESCE(owner,''),COALESCE(lease_until,'') FROM task_state WHERE task_id=?`, id).Scan(&status, &current, &owner, &until)
	if err != nil {
		return out, err
	}
	if current != version {
		return out, &VersionConflict{Current: current}
	}
	expiry, err := time.Parse(time.RFC3339Nano, until)
	if err != nil || status != "running" || owner != actor || !expiry.After(time.Now()) {
		return out, ErrLeaseConflict
	}
	next := time.Now().UTC().Add(lease).Format(time.RFC3339Nano)
	res, err := tx.ExecContext(ctx, `UPDATE task_state SET version=version+1,lease_until=?,updated_at=? WHERE task_id=? AND version=?`, next, nowUTC(), id, version)
	if err != nil {
		return out, err
	}
	n, _ := res.RowsAffected()
	if n != 1 {
		return out, ErrConflict
	}
	if err = insertEvent(ctx, tx, id, status, status, actor, "renew", version+1); err != nil {
		return out, err
	}
	if err = tx.Commit(); err != nil {
		return out, err
	}
	return TaskChange{ID: id, Status: status, Version: version + 1, LeaseUntil: next}, nil
}

// RecoverTask 显式回收已过期的运行任务，不自动假定原执行者已停止。
func RecoverTask(ctx context.Context, root, id, actor, reason string) (TaskChange, error) {
	var out TaskChange
	if strings.TrimSpace(actor) == "" || strings.TrimSpace(reason) == "" {
		return out, fmt.Errorf("actor and reason are required")
	}
	s, err := repository.OpenSession(ctx, root, handlers())
	if err != nil {
		return out, err
	}
	defer s.Close()
	if err = checkFiles(ctx, root, s.DB); err != nil {
		return out, err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	var status, lease string
	var version int
	err = tx.QueryRowContext(ctx, `SELECT status,version,COALESCE(lease_until,'') FROM task_state WHERE task_id=?`, id).Scan(&status, &version, &lease)
	if err != nil {
		return out, err
	}
	expiry, e := time.Parse(time.RFC3339Nano, lease)
	if status != "running" || e != nil || expiry.After(time.Now()) {
		return out, ErrLeaseConflict
	}
	res, err := tx.ExecContext(ctx, `UPDATE task_state SET status='pending',version=version+1,owner=NULL,lease_until=NULL,reason=?,updated_at=? WHERE task_id=? AND version=?`, reason, nowUTC(), id, version)
	if err != nil {
		return out, err
	}
	n, _ := res.RowsAffected()
	if n != 1 {
		return out, ErrConflict
	}
	if err = insertEvent(ctx, tx, id, status, "pending", actor, reason, version+1); err != nil {
		return out, err
	}
	if err = tx.Commit(); err != nil {
		return out, err
	}
	return TaskChange{ID: id, Status: "pending", Version: version + 1}, nil
}

type NextResult struct {
	Items          []TaskSummary  `json:"items"`
	BlockedReasons map[string]int `json:"blockedReasons"`
}

// NextTasks 无副作用地按优先级和稳定键选择可执行任务。
func NextTasks(ctx context.Context, root, module string, limit int) (NextResult, error) {
	result := NextResult{Items: []TaskSummary{}, BlockedReasons: map[string]int{"dependencies": 0, "references": 0}}
	if limit < 1 || limit > 200 {
		return result, fmt.Errorf("invalid limit")
	}
	s, err := repository.OpenSession(ctx, root, handlers())
	if err != nil {
		return result, err
	}
	defer s.Close()
	if err = checkFiles(ctx, root, s.DB); err != nil {
		return result, err
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT t.id,t.module_id,t.title,s.status,s.version FROM tasks t JOIN task_state s ON s.task_id=t.id WHERE (?='' OR t.module_id=?) AND (`+readySQL+`) ORDER BY CASE t.priority WHEN 'high' THEN 0 WHEN 'normal' THEN 1 ELSE 2 END,t.module_id,t.id LIMIT ?`, module, module, limit)
	if err != nil {
		return result, err
	}
	out := []TaskSummary{}
	for rows.Next() {
		var item TaskSummary
		if err = rows.Scan(&item.ID, &item.Module, &item.Title, &item.Status, &item.Version); err != nil {
			return result, err
		}
		item.Ready = true
		out = append(out, item)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return result, err
	}
	result.Items = out
	var deps, refs int
	err = s.DB.QueryRowContext(ctx, `SELECT COALESCE(SUM(EXISTS(SELECT 1 FROM staged_task_dependencies x JOIN tasks mt ON mt.id=x.task_id WHERE mt.module_id=t.module_id) OR EXISTS(SELECT 1 FROM task_dependencies d JOIN task_state ds ON ds.task_id=d.dependency_id WHERE d.task_id=t.id AND ds.status<>'completed')),0),COALESCE(SUM(EXISTS(SELECT 1 FROM task_design_refs r WHERE r.task_id=t.id AND r.resolved=0)),0) FROM tasks t JOIN task_state s ON s.task_id=t.id WHERE s.status='pending' AND (?='' OR t.module_id=?)`, module, module).Scan(&deps, &refs)
	if err != nil {
		return result, err
	}
	result.BlockedReasons["dependencies"] = deps
	result.BlockedReasons["references"] = refs
	return result, nil
}
