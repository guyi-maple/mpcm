package application

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"mpcm/internal/domain"
	"mpcm/internal/repository"
)

var ErrBudget = errors.New("context budget exceeded")

type ContextSection struct {
	Module  string `json:"module"`
	Section string `json:"section"`
	Hash    string `json:"hash"`
	Content string `json:"content"`
}
type ContextDependency struct {
	ID     string `json:"id"`
	Status string `json:"status"`
}
type TaskContext struct {
	TaskID       string              `json:"taskId"`
	Project      map[string]any      `json:"project"`
	Task         domain.Task         `json:"task"`
	Sections     []ContextSection    `json:"sections"`
	Dependencies []ContextDependency `json:"dependencies"`
	Budget       map[string]any      `json:"budget"`
	Omitted      []string            `json:"omitted"`
	ContextHash  string              `json:"contextHash"`
}

// BuildContext 仅载入显式引用的章节及直接依赖，预算按 UTF-8 字节估算。
func BuildContext(ctx context.Context, root, id string, max int) (TaskContext, error) {
	var out TaskContext
	if max < 1 {
		return out, fmt.Errorf("invalid budget")
	}
	s, err := repository.OpenSession(ctx, root, handlers())
	if err != nil {
		return out, err
	}
	defer s.Close()
	if err = checkFiles(ctx, root, s.DB); err != nil {
		return out, err
	}
	tx, err := s.DB.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	var raw string
	err = tx.QueryRowContext(ctx, `SELECT definition_json FROM tasks WHERE id=?`, id).Scan(&raw)
	if err != nil {
		return out, err
	}
	if err = json.Unmarshal([]byte(raw), &out.Task); err != nil {
		return out, err
	}
	b, err := os.ReadFile(filepath.Join(root, ".project", "project.yaml"))
	if err != nil {
		return out, err
	}
	p, err := domain.ParseProject(b)
	if err != nil {
		return out, err
	}
	out.TaskID = id
	out.Project = map[string]any{"objective": p.Objective, "constraints": p.Constraints}
	out.Sections = []ContextSection{}
	out.Dependencies = []ContextDependency{}
	out.Omitted = []string{}
	rows, err := tx.QueryContext(ctx, `SELECT r.module_id,r.section_id,s.byte_start,s.byte_end,s.content_hash FROM task_design_refs r JOIN design_sections s ON s.module_id=r.module_id AND s.section_id=r.section_id WHERE r.task_id=? ORDER BY r.module_id,r.section_id`, id)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var v ContextSection
		var start, end int
		if err = rows.Scan(&v.Module, &v.Section, &start, &end, &v.Hash); err != nil {
			rows.Close()
			return out, err
		}
		data, e := os.ReadFile(filepath.Join(root, ".project", "modules", v.Module, "design.md"))
		if e != nil || start < 0 || end < start || end > len(data) {
			rows.Close()
			return out, ErrStale
		}
		v.Content = string(data[start:end])
		out.Sections = append(out.Sections, v)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return out, err
	}
	rows, err = tx.QueryContext(ctx, `SELECT d.dependency_id,s.status FROM task_dependencies d JOIN task_state s ON s.task_id=d.dependency_id WHERE d.task_id=? ORDER BY d.dependency_id`, id)
	if err != nil {
		return out, err
	}
	for rows.Next() {
		var d ContextDependency
		if err = rows.Scan(&d.ID, &d.Status); err != nil {
			rows.Close()
			return out, err
		}
		out.Dependencies = append(out.Dependencies, d)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return out, err
	}
	var pending int
	if err = tx.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM staged_task_dependencies WHERE task_id=?)+(SELECT count(*) FROM task_design_refs WHERE task_id=? AND resolved=0)`, id, id).Scan(&pending); err != nil {
		return out, err
	}
	if pending > 0 {
		return out, ErrNotReady
	}
	out.ContextHash, err = taskContextHash(ctx, tx, id)
	if err != nil {
		return out, err
	}
	out.Budget = map[string]any{"requested": max, "estimated": 0, "method": "utf8-byte-proxy", "complete": true}
	for i := 0; i < 3; i++ {
		encoded, e := json.Marshal(map[string]any{"ok": true, "data": out})
		if e != nil {
			return out, e
		}
		out.Budget["estimated"] = len(encoded) + 1
	}
	if out.Budget["estimated"].(int) > max {
		return out, fmt.Errorf("%w: required %d", ErrBudget, out.Budget["estimated"])
	}
	return out, nil
}
