package application

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	pcmcontext "mpcm/internal/context"
	"mpcm/internal/domain"
	"mpcm/internal/repository"
)

type modulePayload struct {
	Module string `json:"module"`
	Design []byte `json:"design"`
	Tasks  []byte `json:"tasks"`
}

// indexModule 在单个事务中建立任务、章节和待解析引用索引。
func indexModule(ctx context.Context, tx *sql.Tx, op repository.Operation) error {
	var payload modulePayload
	if err := json.Unmarshal(op.Payload, &payload); err != nil {
		return err
	}
	tf, err := domain.ParseTasks(payload.Tasks)
	if err != nil {
		return err
	}
	sections, err := pcmcontext.Sections(payload.Design)
	if err != nil {
		return err
	}
	if tf.ModuleID != payload.Module {
		return fmt.Errorf("module id mismatch")
	}
	for _, section := range sections {
		if _, err = tx.ExecContext(ctx, `INSERT INTO design_sections VALUES (?,?,?,?,?,?,?)`, payload.Module, section.ID, section.Title, section.Start, section.End, section.Hash, section.EstimatedTokens); err != nil {
			return err
		}
	}
	for _, task := range tf.Tasks {
		definition, err := json.Marshal(task)
		if err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO tasks VALUES (?,?,?,?,?,?)`, task.ID, payload.Module, task.Title, task.Priority, string(definition), hash(definition)); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO task_state(task_id,status,version,updated_at) VALUES (?,'pending',1,strftime('%Y-%m-%dT%H:%M:%SZ','now'))`, task.ID); err != nil {
			return err
		}
	}
	for _, task := range tf.Tasks {
		for _, dep := range task.Dependencies {
			if _, err = tx.ExecContext(ctx, `INSERT INTO staged_task_dependencies VALUES (?,?)`, task.ID, dep); err != nil {
				return err
			}
		}
		for _, ref := range task.DesignRefs {
			if _, err = tx.ExecContext(ctx, `INSERT INTO task_design_refs(task_id,module_id,section_id,resolved) VALUES (?,?,?,0)`, task.ID, ref.Module, ref.Section); err != nil {
				return err
			}
		}
	}
	// 引用在目标出现时统一解析；正式依赖表始终满足外键。
	if _, err = tx.ExecContext(ctx, `INSERT INTO task_dependencies SELECT s.task_id,s.dependency_id FROM staged_task_dependencies s JOIN tasks t ON t.id=s.dependency_id`); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM staged_task_dependencies WHERE dependency_id IN (SELECT id FROM tasks)`); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `UPDATE task_design_refs SET resolved=EXISTS(SELECT 1 FROM design_sections s WHERE s.module_id=task_design_refs.module_id AND s.section_id=task_design_refs.section_id)`); err != nil {
		return err
	}
	var cycle int
	if err = tx.QueryRowContext(ctx, `WITH RECURSIVE reach(origin,node) AS (SELECT task_id,dependency_id FROM task_dependencies UNION SELECT reach.origin,d.dependency_id FROM reach JOIN task_dependencies d ON d.task_id=reach.node) SELECT EXISTS(SELECT 1 FROM reach WHERE origin=node)`).Scan(&cycle); err != nil {
		return err
	}
	if cycle != 0 {
		return fmt.Errorf("task dependency cycle")
	}
	for _, f := range []struct {
		name string
		data []byte
	}{{"design.md", payload.Design}, {"tasks.yaml", payload.Tasks}} {
		rel := filepath.ToSlash(filepath.Join(".project", "modules", payload.Module, f.name))
		if _, err = tx.ExecContext(ctx, `INSERT INTO file_index VALUES (?,?,?,strftime('%Y-%m-%dT%H:%M:%SZ','now'))`, rel, hash(f.data), len(f.data)); err != nil {
			return err
		}
	}
	return nil
}

// ImportModule 首次导入模块；完全相同的重复导入没有副作用。
func ImportModule(ctx context.Context, root, module string, design, tasks []byte) error {
	return importModule(ctx, root, module, design, tasks, nil)
}

// importModule 的故障钩子仅用于验证实际导入的中断恢复。
func importModule(ctx context.Context, root, module string, design, tasks []byte, hook func(string) error) error {
	if len(design) > domain.MaxInputBytes {
		return fmt.Errorf("design file too large")
	}
	tf, err := domain.ParseTasks(tasks)
	if err != nil {
		return err
	}
	if tf.ModuleID != module {
		return fmt.Errorf("module id mismatch")
	}
	if _, err = pcmcontext.Sections(design); err != nil {
		return err
	}
	session, err := repository.OpenSession(ctx, root, handlers())
	if err != nil {
		return err
	}
	defer session.Close()
	if err = checkFiles(ctx, root, session.DB); err != nil {
		return err
	}
	projectFile, err := os.ReadFile(filepath.Join(root, ".project", "project.yaml"))
	if err != nil {
		return err
	}
	var indexedHash string
	if err = session.DB.QueryRowContext(ctx, `SELECT sha256 FROM file_index WHERE relative_path='.project/project.yaml'`).Scan(&indexedHash); err != nil {
		return err
	}
	if indexedHash != hash(projectFile) {
		return ErrStale
	}
	var exists int
	if err = session.DB.QueryRowContext(ctx, `SELECT count(*) FROM modules WHERE id=?`, module).Scan(&exists); err != nil {
		return err
	}
	if exists == 0 {
		return fmt.Errorf("module not found: %s: %w", module, sql.ErrNoRows)
	}
	for _, rel := range []string{filepath.Join(".project", "modules"), filepath.Join(".project", "modules", module)} {
		if err = repository.EnsureDir(root, rel); err != nil {
			return err
		}
	}
	paths := []string{filepath.Join(".project", "modules", module, "design.md"), filepath.Join(".project", "modules", module, "tasks.yaml")}
	data := [][]byte{design, tasks}
	already := 0
	for i, path := range paths {
		full := filepath.Join(root, path)
		info, statErr := os.Lstat(full)
		if statErr == nil && !info.Mode().IsRegular() {
			return fmt.Errorf("invalid module file")
		}
		if statErr != nil && !errors.Is(statErr, os.ErrNotExist) {
			return statErr
		}
		b, e := os.ReadFile(full)
		if e == nil {
			if hash(b) != hash(data[i]) {
				return ErrExists
			}
			already++
		} else if !errors.Is(e, os.ErrNotExist) {
			return e
		}
	}
	if already == 2 {
		for i, path := range paths {
			var indexed string
			err := session.DB.QueryRowContext(ctx, `SELECT sha256 FROM file_index WHERE relative_path=?`, filepath.ToSlash(path)).Scan(&indexed)
			if err != nil || indexed != hash(data[i]) {
				return ErrStale
			}
		}
		return nil
	}
	if already != 0 {
		return repository.ErrRecoveryRequired
	}
	payload, err := json.Marshal(modulePayload{module, design, tasks})
	if err != nil {
		return err
	}
	op := repository.Operation{Payload: payload}
	// 预先在回滚事务中运行完整索引校验，避免失败后留下已替换文件。
	tx, err := session.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	err = indexModule(ctx, tx, op)
	_ = tx.Rollback()
	if err != nil {
		return err
	}
	return repository.ApplyFiles(ctx, root, session.DB, "module-import", []repository.FileInput{{Path: paths[0], Data: design}, {Path: paths[1], Data: tasks}}, payload, indexModule, hook)
}
