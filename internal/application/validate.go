package application

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"mpcm/internal/repository"
)

// checkFiles 检查索引中的每个定义文件，禁止穿越及符号链接。
func checkFiles(ctx context.Context, root string, db *sql.DB) error {
	rows, err := db.QueryContext(ctx, `SELECT relative_path,sha256 FROM file_index ORDER BY relative_path`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var rel, want string
		if err = rows.Scan(&rel, &want); err != nil {
			return err
		}
		native := filepath.FromSlash(rel)
		if filepath.IsAbs(native) || native == ".." || strings.HasPrefix(native, ".."+string(filepath.Separator)) {
			return ErrStale
		}
		path := root
		for _, part := range strings.Split(native, string(filepath.Separator)) {
			path = filepath.Join(path, part)
			info, e := os.Lstat(path)
			if e != nil || info.Mode()&os.ModeSymlink != 0 {
				return ErrStale
			}
		}
		b, e := os.ReadFile(path)
		if e != nil || hash(b) != want {
			return ErrStale
		}
	}
	return rows.Err()
}

// Validate 检查定义文件、外键、未导入模块及未解析引用。
func Validate(ctx context.Context, root string) error {
	s, err := repository.OpenSession(ctx, root, handlers())
	if err != nil {
		return err
	}
	defer s.Close()
	if err = checkFiles(ctx, root, s.DB); err != nil {
		return err
	}
	var found int
	if err = s.DB.QueryRowContext(ctx, `SELECT count(*) FROM file_index WHERE relative_path='.project/project.yaml'`).Scan(&found); err != nil {
		return err
	}
	if found != 1 {
		return ErrStale
	}
	for _, check := range []struct{ query, message string }{
		{`SELECT count(*) FROM modules m WHERE NOT EXISTS (SELECT 1 FROM file_index f WHERE f.relative_path='.project/modules/'||m.id||'/tasks.yaml')`, "modules not imported"},
		{`SELECT count(*) FROM staged_task_dependencies`, "unresolved task dependencies"},
		{`SELECT count(*) FROM task_design_refs WHERE resolved=0`, "unresolved design references"},
	} {
		var n int
		if err = s.DB.QueryRowContext(ctx, check.query).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			return fmt.Errorf("%s: %d", check.message, n)
		}
	}
	rows, err := s.DB.QueryContext(ctx, `PRAGMA foreign_key_check`)
	if err != nil {
		return err
	}
	defer rows.Close()
	if rows.Next() {
		return errors.New("database foreign key violation")
	}
	return rows.Err()
}
