package application

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"

	pcmcontext "mpcm/internal/context"
	"mpcm/internal/domain"
	"mpcm/internal/repository"
)

// replaceDesignIndex 只允许调整现有任务的设计引用；状态、版本及事件均保留。
func replaceDesignIndex(ctx context.Context, tx *sql.Tx, op repository.Operation) error {
	var p modulePayload
	if err := json.Unmarshal(op.Payload, &p); err != nil {
		return err
	}
	tf, err := domain.ParseTasks(p.Tasks)
	if err != nil {
		return err
	}
	if tf.ModuleID != p.Module {
		return fmt.Errorf("module mismatch")
	}
	sections, err := pcmcontext.Sections(p.Design)
	if err != nil {
		return err
	}
	var count int
	if err = tx.QueryRowContext(ctx, `SELECT count(*) FROM tasks WHERE module_id=?`, p.Module).Scan(&count); err != nil {
		return err
	}
	if count != len(tf.Tasks) {
		return fmt.Errorf("task set cannot change")
	}
	for _, t := range tf.Tasks {
		var oldJSON string
		if err = tx.QueryRowContext(ctx, `SELECT definition_json FROM tasks WHERE id=? AND module_id=?`, t.ID, p.Module).Scan(&oldJSON); err != nil {
			return err
		}
		var old domain.Task
		if err = json.Unmarshal([]byte(oldJSON), &old); err != nil {
			return err
		}
		old.DesignRefs = t.DesignRefs
		if !reflect.DeepEqual(old, t) {
			return fmt.Errorf("only designRefs may change: %s", t.ID)
		}
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM design_sections WHERE module_id=?`, p.Module); err != nil {
		return err
	}
	for _, s := range sections {
		if _, err = tx.ExecContext(ctx, `INSERT INTO design_sections VALUES(?,?,?,?,?,?,?)`, p.Module, s.ID, s.Title, s.Start, s.End, s.Hash, s.EstimatedTokens); err != nil {
			return err
		}
	}
	for _, t := range tf.Tasks {
		b, e := json.Marshal(t)
		if e != nil {
			return e
		}
		if _, e = tx.ExecContext(ctx, `UPDATE tasks SET definition_json=?,definition_hash=? WHERE id=?`, string(b), hash(b), t.ID); e != nil {
			return e
		}
		if _, e = tx.ExecContext(ctx, `DELETE FROM task_design_refs WHERE task_id=?`, t.ID); e != nil {
			return e
		}
		for _, r := range t.DesignRefs {
			if _, e = tx.ExecContext(ctx, `INSERT INTO task_design_refs VALUES(?,?,?,0)`, t.ID, r.Module, r.Section); e != nil {
				return e
			}
		}
	}
	if _, err = tx.ExecContext(ctx, `UPDATE task_design_refs SET resolved=EXISTS(SELECT 1 FROM design_sections s WHERE s.module_id=task_design_refs.module_id AND s.section_id=task_design_refs.section_id)`); err != nil {
		return err
	}
	if err = tx.QueryRowContext(ctx, `SELECT count(*) FROM task_design_refs WHERE resolved=0`).Scan(&count); err != nil {
		return err
	}
	if count > 0 {
		return fmt.Errorf("unresolved design references: %d", count)
	}
	for _, f := range []struct {
		name string
		data []byte
	}{{"design.md", p.Design}, {"tasks.yaml", p.Tasks}} {
		rel := filepath.ToSlash(filepath.Join(".project", "modules", p.Module, f.name))
		if _, err = tx.ExecContext(ctx, `UPDATE file_index SET sha256=?,size=?,indexed_at=strftime('%Y-%m-%dT%H:%M:%SZ','now') WHERE relative_path=?`, hash(f.data), len(f.data), rel); err != nil {
			return err
		}
	}
	return nil
}

// ReplaceDesign 使用预期哈希与可恢复的双文件操作更新设计及引用。
func ReplaceDesign(ctx context.Context, root, module string, design, tasks []byte, expectedDesign, expectedTasks string) error {
	if len(design) > domain.MaxInputBytes || len(tasks) > domain.MaxInputBytes {
		return fmt.Errorf("input too large")
	}
	tf, err := domain.ParseTasks(tasks)
	if err != nil {
		return err
	}
	if tf.ModuleID != module {
		return fmt.Errorf("module mismatch")
	}
	if _, err = pcmcontext.Sections(design); err != nil {
		return err
	}
	s, err := repository.OpenSession(ctx, root, handlers())
	if err != nil {
		return err
	}
	defer s.Close()
	if err = checkFiles(ctx, root, s.DB); err != nil {
		return err
	}
	paths := []string{filepath.Join(".project", "modules", module, "design.md"), filepath.Join(".project", "modules", module, "tasks.yaml")}
	for i, want := range []string{expectedDesign, expectedTasks} {
		b, e := os.ReadFile(filepath.Join(root, paths[i]))
		if e != nil {
			return e
		}
		if ProjectHash(b) != want {
			return ErrConflict
		}
	}
	payload, err := json.Marshal(modulePayload{module, design, tasks})
	if err != nil {
		return err
	}
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	err = replaceDesignIndex(ctx, tx, repository.Operation{Payload: payload})
	_ = tx.Rollback()
	if err != nil {
		return err
	}
	return repository.ApplyFiles(ctx, root, s.DB, "replace-design", []repository.FileInput{{Path: paths[0], Data: design}, {Path: paths[1], Data: tasks}}, payload, replaceDesignIndex, nil)
}
