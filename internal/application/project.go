// Package application 实现工作区用例及事务边界。
package application

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"mpcm/internal/domain"
	"mpcm/internal/repository"
)

var ErrExists = errors.New("project already exists")
var ErrStale = errors.New("project index is stale")
var ErrConflict = errors.New("project hash has changed")

func hash(b []byte) string { sum := sha256.Sum256(b); return hex.EncodeToString(sum[:]) }

// indexProject 根据日志中的完整定义重建项目及模块索引。
func indexProject(ctx context.Context, tx *sql.Tx, op repository.Operation) error {
	var content []byte
	if err := json.Unmarshal(op.Payload, &content); err != nil {
		return err
	}
	p, err := domain.ParseProject(content)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO file_index(relative_path,sha256,size,indexed_at) VALUES('.project/project.yaml',?,?,strftime('%Y-%m-%dT%H:%M:%SZ','now')) ON CONFLICT(relative_path) DO UPDATE SET sha256=excluded.sha256,size=excluded.size,indexed_at=excluded.indexed_at`, hash(content), len(content)); err != nil {
		return err
	}
	for _, m := range p.Modules {
		if _, err = tx.ExecContext(ctx, `INSERT INTO modules(id,name,definition_hash,indexed_at) VALUES(?,?,?,strftime('%Y-%m-%dT%H:%M:%SZ','now')) ON CONFLICT(id) DO UPDATE SET name=excluded.name,definition_hash=excluded.definition_hash,indexed_at=excluded.indexed_at`, m.ID, m.Name, hash(content)); err != nil {
			return err
		}
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM module_dependencies`); err != nil {
		return err
	}
	for _, m := range p.Modules {
		for _, d := range m.Dependencies {
			if _, err = tx.ExecContext(ctx, `INSERT INTO module_dependencies VALUES (?,?)`, m.ID, d); err != nil {
				return err
			}
		}
	}
	return nil
}
func handlers() map[string]repository.ApplyIndex {
	return map[string]repository.ApplyIndex{"project-definition": indexProject, "module-import": indexModule, "replace-design": replaceDesignIndex}
}

// Init 校验定义后创建工作区；不覆盖既有项目。
func Init(ctx context.Context, root string, content []byte) (domain.Project, error) {
	p, err := domain.ParseProject(content)
	if err != nil {
		return p, err
	}
	root, err = filepath.Abs(root)
	if err != nil {
		return p, err
	}
	info, err := os.Lstat(filepath.Join(root, ".project"))
	if err == nil {
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return p, fmt.Errorf("invalid .project directory")
		}
	} else if errors.Is(err, os.ErrNotExist) {
		if err = repository.EnsureDir(root, ".project"); err != nil {
			return p, err
		}
	} else {
		return p, err
	}
	session, err := repository.OpenSession(ctx, root, handlers())
	if err != nil {
		return p, err
	}
	defer session.Close()
	target := filepath.Join(root, ".project", "project.yaml")
	if _, err = os.Lstat(target); err == nil {
		return p, ErrExists
	} else if !errors.Is(err, os.ErrNotExist) {
		return p, err
	}
	payload, err := json.Marshal(content)
	if err != nil {
		return p, err
	}
	err = repository.ApplyFile(ctx, root, session.DB, "project-definition", filepath.Join(".project", "project.yaml"), content, payload, indexProject, nil)
	return p, err
}

// ReadProject 读取已验证索引，拒绝外部修改后的陈旧数据。
func ReadProject(ctx context.Context, root string) (domain.Project, string, error) {
	var p domain.Project
	session, err := repository.OpenSession(ctx, root, handlers())
	if err != nil {
		return p, "", err
	}
	defer session.Close()
	if err = checkFiles(ctx, root, session.DB); err != nil {
		return p, "", err
	}
	path := filepath.Join(root, ".project", "project.yaml")
	info, err := os.Lstat(path)
	if err != nil {
		return p, "", err
	}
	if !info.Mode().IsRegular() {
		return p, "", fmt.Errorf("invalid project file")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return p, "", err
	}
	var expected string
	err = session.DB.QueryRowContext(ctx, `SELECT sha256 FROM file_index WHERE relative_path='.project/project.yaml'`).Scan(&expected)
	if errors.Is(err, sql.ErrNoRows) || err == nil && expected != hash(b) {
		return p, "", ErrStale
	}
	if err != nil {
		return p, "", err
	}
	p, err = domain.ParseProject(b)
	return p, ProjectHash(b), err
}

// UpdateProject 使用预期哈希比较并交换定义，保留所有已有模块。
func UpdateProject(ctx context.Context, root string, content []byte, expected string) (domain.Project, error) {
	p, err := domain.ParseProject(content)
	if err != nil {
		return p, err
	}
	session, err := repository.OpenSession(ctx, root, handlers())
	if err != nil {
		return p, err
	}
	defer session.Close()
	if err = checkFiles(ctx, root, session.DB); err != nil {
		return p, err
	}
	path := filepath.Join(root, ".project", "project.yaml")
	info, err := os.Lstat(path)
	if err != nil {
		return p, err
	}
	if !info.Mode().IsRegular() {
		return p, fmt.Errorf("invalid project file")
	}
	old, err := os.ReadFile(path)
	if err != nil {
		return p, err
	}
	var indexed string
	if err = session.DB.QueryRowContext(ctx, `SELECT sha256 FROM file_index WHERE relative_path='.project/project.yaml'`).Scan(&indexed); err != nil {
		return p, err
	}
	if indexed != hash(old) {
		return p, ErrStale
	}
	if strings.TrimPrefix(expected, "sha256:") != hash(old) {
		return p, ErrConflict
	}
	prior, err := domain.ParseProject(old)
	if err != nil {
		return p, err
	}
	present := map[string]bool{}
	for _, m := range p.Modules {
		present[m.ID] = true
	}
	for _, m := range prior.Modules {
		if !present[m.ID] {
			return p, fmt.Errorf("cannot remove module %s", m.ID)
		}
	}
	payload, err := json.Marshal(content)
	if err != nil {
		return p, err
	}
	err = repository.ApplyFile(ctx, root, session.DB, "project-definition", filepath.Join(".project", "project.yaml"), content, payload, indexProject, nil)
	return p, err
}

// ProjectHash 是项目定义内容的稳定 SHA-256 标识。
func ProjectHash(content []byte) string { return "sha256:" + hash(content) }
