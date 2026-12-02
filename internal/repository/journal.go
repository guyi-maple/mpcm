package repository

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ErrRecoveryRequired 表示日志或文件状态无法安全地自动恢复。
var ErrRecoveryRequired = errors.New("recovery required")

// Operation 是写入磁盘的可重放操作；Payload 由调用方的确定性处理器解释。
type Operation struct {
	ID      string          `json:"id"`
	Kind    string          `json:"kind"`
	Path    string          `json:"path"`
	Temp    string          `json:"temp"`
	OldHash string          `json:"oldHash"`
	NewHash string          `json:"newHash"`
	Stage   string          `json:"stage"`
	Payload json.RawMessage `json:"payload"`
	Files   []FileChange    `json:"files,omitempty"`
}

// FileChange 保存单个目标文件的恢复信息。
type FileChange struct {
	Path    string `json:"path"`
	Temp    string `json:"temp"`
	OldHash string `json:"oldHash"`
	NewHash string `json:"newHash"`
}

// FileInput 是一个需要原子协调的定义文件。
type FileInput struct {
	Path string
	Data []byte
}

// ApplyIndex 必须只通过给定事务执行数据库修改，并可根据日志重放。
type ApplyIndex func(context.Context, *sql.Tx, Operation) error

func hashFile(path string) (string, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return "absent", nil
	}
	if err != nil {
		return "", err
	}
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:]), nil
}

// safePath 拒绝目录穿越和任何已有路径分量中的符号链接。
func safePath(root, rel string) (string, error) {
	if rel == "" || filepath.IsAbs(rel) || filepath.Clean(rel) != rel || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("unsafe path: %q", rel)
	}
	p := root
	for _, part := range strings.Split(rel, string(filepath.Separator)) {
		p = filepath.Join(p, part)
		info, err := os.Lstat(p)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		if err == nil && info.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("symlink in path: %s", rel)
		}
	}
	return p, nil
}

func writeSync(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	return closeErr
}

func saveJournal(path string, op Operation) error {
	b, err := json.Marshal(op)
	if err != nil {
		return err
	}
	tmp := path + ".new"
	_ = os.Remove(tmp)
	if err = writeSync(tmp, b); err != nil {
		return err
	}
	if err = replaceFile(tmp, path); err != nil {
		return err
	}
	return syncDir(filepath.Dir(path))
}

// ApplyFile 在调用者持有工作区锁时记录意图、替换文件并提交索引。
// hook 用于故障注入；生产调用传 nil。失败后必须先调用 Recover。
func ApplyFile(ctx context.Context, root string, db *sql.DB, kind, rel string, data []byte, payload json.RawMessage, apply ApplyIndex, hook func(string) error) error {
	return ApplyFiles(ctx, root, db, kind, []FileInput{{Path: rel, Data: data}}, payload, apply, hook)
}

// reservedPath 防止定义操作覆盖数据库、日志或锁文件。
func reservedPath(rel string) bool {
	for _, name := range []string{"context.db", "context.db-wal", "context.db-shm", "operation.json", "operation.json.new", "locks"} {
		p := filepath.Join(".project", name)
		if rel == p || strings.HasPrefix(rel, p+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

// ApplyFiles 在锁保护下记录整个文件集合，恢复时只向前完成操作。
func ApplyFiles(ctx context.Context, root string, db *sql.DB, kind string, inputs []FileInput, payload json.RawMessage, apply ApplyIndex, hook func(string) error) error {
	if kind == "" || apply == nil || !json.Valid(payload) || len(inputs) == 0 {
		return fmt.Errorf("invalid operation")
	}
	journal, err := safePath(root, filepath.Join(".project", "operation.json"))
	if err != nil {
		return err
	}
	if _, err = os.Lstat(journal); err == nil {
		return ErrRecoveryRequired
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	var id [16]byte
	if _, err = rand.Read(id[:]); err != nil {
		return err
	}
	idstr := hex.EncodeToString(id[:])
	op := Operation{ID: idstr, Kind: kind, Stage: "intent", Payload: payload}
	seen := map[string]bool{}
	var temps []string
	cleanup := func() {
		for _, p := range temps {
			_ = os.Remove(p)
		}
	}
	for i, input := range inputs {
		rel := input.Path
		if seen[rel] || reservedPath(rel) {
			cleanup()
			return fmt.Errorf("duplicate or reserved workspace path")
		}
		seen[rel] = true
		target, e := safePath(root, rel)
		if e != nil {
			cleanup()
			return e
		}
		old, e := hashFile(target)
		if e != nil {
			cleanup()
			return e
		}
		tempRel := filepath.Join(filepath.Dir(rel), fmt.Sprintf(".pcm-%s-%d.tmp", idstr, i))
		temp, e := safePath(root, tempRel)
		if e != nil {
			cleanup()
			return e
		}
		if e = writeSync(temp, input.Data); e != nil {
			cleanup()
			return e
		}
		temps = append(temps, temp)
		if e = syncDir(filepath.Dir(temp)); e != nil {
			cleanup()
			return e
		}
		sum := sha256.Sum256(input.Data)
		op.Files = append(op.Files, FileChange{Path: rel, Temp: tempRel, OldHash: old, NewHash: hex.EncodeToString(sum[:])})
	}
	if err = saveJournal(journal, op); err != nil {
		if _, e := os.Lstat(journal); errors.Is(e, os.ErrNotExist) {
			cleanup()
		}
		return err
	}
	return recoverOperation(ctx, root, db, journal, op, apply, hook)
}

// Recover 在读取或写入工作区之前调用，且调用者必须持有工作区锁。
// 未知操作类型、外部文件修改或缺失临时文件都会明确报错，绝不猜测。
func Recover(ctx context.Context, root string, db *sql.DB, handlers map[string]ApplyIndex) error {
	journal, err := safePath(root, filepath.Join(".project", "operation.json"))
	if err != nil {
		return err
	}
	b, err := os.ReadFile(journal)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var op Operation
	if err = json.Unmarshal(b, &op); err != nil {
		return fmt.Errorf("%w: invalid journal", ErrRecoveryRequired)
	}
	apply := handlers[op.Kind]
	if apply == nil {
		return fmt.Errorf("%w: unknown operation", ErrRecoveryRequired)
	}
	return recoverOperation(ctx, root, db, journal, op, apply, nil)
}

func recoverOperation(ctx context.Context, root string, db *sql.DB, journal string, op Operation, apply ApplyIndex, hook func(string) error) error {
	fail := func(stage string) error {
		if hook != nil {
			return hook(stage)
		}
		return nil
	}
	if len(op.ID) != 32 {
		return fmt.Errorf("%w: invalid operation id", ErrRecoveryRequired)
	}
	// 兼容旧版单文件日志，避免升级时遗失未完成操作。
	if len(op.Files) == 0 && op.Path != "" {
		op.Files = []FileChange{{Path: op.Path, Temp: op.Temp, OldHash: op.OldHash, NewHash: op.NewHash}}
	}
	if len(op.Files) == 0 || (op.Stage != "intent" && op.Stage != "files-applied" && op.Stage != "db-applied") {
		return ErrRecoveryRequired
	}
	if err := fail("intent"); err != nil {
		return err
	}
	// 先检查全部文件，避免发现后续冲突之前修改前面的目标。
	var temps, targets []string
	seen := map[string]bool{}
	for i, f := range op.Files {
		legacy := len(op.Files) == 1 && filepath.Base(f.Temp) == ".pcm-"+op.ID+".tmp"
		if reservedPath(f.Path) || seen[f.Path] || (!legacy && filepath.Base(f.Temp) != fmt.Sprintf(".pcm-%s-%d.tmp", op.ID, i)) || filepath.Dir(f.Temp) != filepath.Dir(f.Path) {
			return fmt.Errorf("%w: invalid journal paths", ErrRecoveryRequired)
		}
		seen[f.Path] = true
		target, err := safePath(root, f.Path)
		if err != nil {
			return err
		}
		temp, err := safePath(root, f.Temp)
		if err != nil {
			return err
		}
		targets = append(targets, target)
		temps = append(temps, temp)
		current, err := hashFile(target)
		if err != nil {
			return err
		}
		if current != f.NewHash {
			if op.Stage != "intent" || current != f.OldHash {
				return fmt.Errorf("%w: target changed", ErrRecoveryRequired)
			}
			h, err := hashFile(temp)
			if err != nil || h != f.NewHash {
				return fmt.Errorf("%w: temporary file unavailable", ErrRecoveryRequired)
			}
		}
	}
	for i, f := range op.Files {
		current, err := hashFile(targets[i])
		if err != nil {
			return err
		}
		if current != f.NewHash {
			if current != f.OldHash {
				return fmt.Errorf("%w: target changed", ErrRecoveryRequired)
			}
			if err = replaceFile(temps[i], targets[i]); err != nil {
				return err
			}
		}
		if err = syncDir(filepath.Dir(targets[i])); err != nil {
			return err
		}
		if err = fail("file-replaced"); err != nil {
			return err
		}
	}
	op.Stage = "files-applied"
	var err error
	if err = saveJournal(journal, op); err != nil {
		return err
	}
	if err = fail("files-applied"); err != nil {
		return err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var exists int
	if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM applied_operations WHERE id=?", op.ID).Scan(&exists); err != nil {
		return err
	}
	if exists == 0 {
		if err = apply(ctx, tx, op); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO applied_operations VALUES (?, strftime('%Y-%m-%dT%H:%M:%SZ','now'))", op.ID); err != nil {
			return err
		}
	}
	if err = fail("before-db-commit"); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	if err = fail("db-committed"); err != nil {
		return err
	}
	op.Stage = "db-applied"
	if err = saveJournal(journal, op); err != nil {
		return err
	}
	if err = fail("db-applied"); err != nil {
		return err
	}
	if err = os.Remove(journal); err != nil {
		return err
	}
	if err = syncDir(filepath.Dir(journal)); err != nil {
		return err
	}
	for _, temp := range temps {
		if err = os.Remove(temp); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err = syncDir(filepath.Dir(temp)); err != nil {
			return err
		}
	}
	return nil
}
