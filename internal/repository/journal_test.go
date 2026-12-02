package repository

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestRecoveryAtEachStage(t *testing.T) {
	for _, stage := range []string{"intent", "file-replaced", "files-applied", "before-db-commit", "db-committed", "db-applied"} {
		t.Run(stage, func(t *testing.T) {
			root := t.TempDir()
			dir := filepath.Join(root, ".project")
			if err := os.Mkdir(dir, 0700); err != nil {
				t.Fatal(err)
			}
			target := filepath.Join(dir, "definition.yaml")
			if err := os.WriteFile(target, []byte("old"), 0600); err != nil {
				t.Fatal(err)
			}
			db, err := Open(filepath.Join(dir, "context.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			apply := func(ctx context.Context, tx *sql.Tx, op Operation) error {
				_, err := tx.ExecContext(ctx, `INSERT INTO project_meta(key,value) VALUES ('count','1') ON CONFLICT(key) DO UPDATE SET value=CAST(value AS INTEGER)+1`)
				return err
			}
			injected := errors.New("interrupted")
			err = ApplyFile(context.Background(), root, db, "index", filepath.Join(".project", "definition.yaml"), []byte("new"), json.RawMessage(`{}`), apply, func(s string) error {
				if s == stage {
					return injected
				}
				return nil
			})
			if !errors.Is(err, injected) {
				t.Fatalf("expected interruption: %v", err)
			}
			if err = Recover(context.Background(), root, db, map[string]ApplyIndex{"index": apply}); err != nil {
				t.Fatal(err)
			}
			if err = Recover(context.Background(), root, db, map[string]ApplyIndex{"index": apply}); err != nil {
				t.Fatal(err)
			}
			b, err := os.ReadFile(target)
			if err != nil || string(b) != "new" {
				t.Fatalf("file %q: %v", b, err)
			}
			var count string
			if err = db.QueryRow("SELECT value FROM project_meta WHERE key='count'").Scan(&count); err != nil || count != "1" {
				t.Fatalf("count %s: %v", count, err)
			}
		})
	}
}
func TestRecoveryRejectsExternalChange(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, ".project")
	os.Mkdir(dir, 0700)
	target := filepath.Join(dir, "def")
	os.WriteFile(target, []byte("old"), 0600)
	db, err := Open(filepath.Join(dir, "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	apply := func(context.Context, *sql.Tx, Operation) error { return nil }
	_ = ApplyFile(context.Background(), root, db, "x", filepath.Join(".project", "def"), []byte("new"), json.RawMessage(`{}`), apply, func(string) error { return errors.New("stop") })
	os.WriteFile(target, []byte("external"), 0600)
	if err = Recover(context.Background(), root, db, map[string]ApplyIndex{"x": apply}); !errors.Is(err, ErrRecoveryRequired) {
		t.Fatalf("got %v", err)
	}
}
func TestSafePath(t *testing.T) {
	root := t.TempDir()
	if _, err := safePath(root, "../escape"); err == nil {
		t.Fatal("accepted traversal")
	}
	if err := os.Symlink(t.TempDir(), filepath.Join(root, "link")); err != nil {
		t.Skip(err)
	}
	if _, err := safePath(root, filepath.Join("link", "file")); err == nil {
		t.Fatal("accepted symlink")
	}
}

// 子进程直接退出，覆盖进程被终止时不会执行 defer 的情况。
func TestProcessCrashRecovery(t *testing.T) {
	if root := os.Getenv("PCM_CRASH_ROOT"); root != "" {
		db, err := Open(filepath.Join(root, ".project", "context.db"))
		if err != nil {
			os.Exit(91)
		}
		apply := func(ctx context.Context, tx *sql.Tx, op Operation) error {
			_, err := tx.ExecContext(ctx, "INSERT INTO project_meta VALUES ('crash','recovered')")
			return err
		}
		_ = ApplyFile(context.Background(), root, db, "crash", filepath.Join(".project", "def"), []byte("new"), json.RawMessage(`{}`), apply, func(stage string) error {
			if stage == os.Getenv("PCM_CRASH_STAGE") {
				os.Exit(42)
			}
			return nil
		})
		os.Exit(92)
	}
	for _, stage := range []string{"intent", "file-replaced", "files-applied", "before-db-commit", "db-committed", "db-applied"} {
		t.Run(stage, func(t *testing.T) {
			root := t.TempDir()
			if err := os.Mkdir(filepath.Join(root, ".project"), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(root, ".project", "def"), []byte("old"), 0600); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(os.Args[0], "-test.run=^TestProcessCrashRecovery$")
			cmd.Env = append(os.Environ(), "PCM_CRASH_ROOT="+root, "PCM_CRASH_STAGE="+stage)
			err := cmd.Run()
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.ExitCode() != 42 {
				t.Fatalf("child: %v", err)
			}
			apply := func(ctx context.Context, tx *sql.Tx, op Operation) error {
				_, err := tx.ExecContext(ctx, "INSERT INTO project_meta VALUES ('crash','recovered')")
				return err
			}
			session, err := OpenSession(context.Background(), root, map[string]ApplyIndex{"crash": apply})
			if err != nil {
				t.Fatal(err)
			}
			defer session.Close()
			var value string
			if err = session.DB.QueryRow("SELECT value FROM project_meta WHERE key='crash'").Scan(&value); err != nil || value != "recovered" {
				t.Fatalf("value=%q err=%v", value, err)
			}
		})
	}
}

func TestSessionRejectsSymlinkedProject(t *testing.T) {
	root := t.TempDir()
	if err := os.Symlink(t.TempDir(), filepath.Join(root, ".project")); err != nil {
		t.Skip(err)
	}
	if session, err := OpenSession(context.Background(), root, nil); err == nil {
		session.Close()
		t.Fatal("接受了符号链接工作区")
	}
}
func TestRejectReservedTarget(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, ".project"), 0700); err != nil {
		t.Fatal(err)
	}
	db, err := Open(filepath.Join(root, ".project", "context.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	err = ApplyFile(context.Background(), root, db, "x", filepath.Join(".project", "context.db"), []byte("bad"), json.RawMessage(`{}`), func(context.Context, *sql.Tx, Operation) error { return nil }, nil)
	if err == nil {
		t.Fatal("允许覆盖数据库")
	}
}

func TestMultiFileRecovery(t *testing.T) {
	for _, stopAt := range []int{1, 2} {
		t.Run(fmt.Sprint(stopAt), func(t *testing.T) {
			root := t.TempDir()
			dir := filepath.Join(root, ".project")
			if err := os.Mkdir(dir, 0700); err != nil {
				t.Fatal(err)
			}
			db, err := Open(filepath.Join(dir, "context.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			inputs := []FileInput{{Path: filepath.Join(".project", "design.md"), Data: []byte("design")}, {Path: filepath.Join(".project", "tasks.yaml"), Data: []byte("tasks")}}
			apply := func(ctx context.Context, tx *sql.Tx, op Operation) error {
				_, err := tx.ExecContext(ctx, "INSERT INTO project_meta VALUES ('indexed','yes')")
				return err
			}
			stopped := 0
			err = ApplyFiles(context.Background(), root, db, "multi", inputs, json.RawMessage(`{}`), apply, func(stage string) error {
				if stage == "file-replaced" {
					stopped++
					if stopped == stopAt {
						return errors.New("interrupted")
					}
				}
				return nil
			})
			if err == nil {
				t.Fatal("预期中断")
			}
			if err = Recover(context.Background(), root, db, map[string]ApplyIndex{"multi": apply}); err != nil {
				t.Fatal(err)
			}
			for _, input := range inputs {
				b, err := os.ReadFile(filepath.Join(root, input.Path))
				if err != nil || !bytes.Equal(b, input.Data) {
					t.Fatalf("文件错误 %s: %v", input.Path, err)
				}
			}
			var n int
			if err = db.QueryRow("SELECT count(*) FROM project_meta WHERE key='indexed'").Scan(&n); err != nil || n != 1 {
				t.Fatalf("索引错误 %d %v", n, err)
			}
		})
	}
}

func TestMultiFileRecoveryPreflightsAllTargets(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, ".project")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	db, err := Open(filepath.Join(dir, "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	inputs := []FileInput{{Path: filepath.Join(".project", "a"), Data: []byte("new-a")}, {Path: filepath.Join(".project", "b"), Data: []byte("new-b")}}
	for _, f := range inputs {
		if err = os.WriteFile(filepath.Join(root, f.Path), []byte("old"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	apply := func(context.Context, *sql.Tx, Operation) error { return nil }
	stop := errors.New("stop")
	err = ApplyFiles(context.Background(), root, db, "multi", inputs, json.RawMessage(`{}`), apply, func(stage string) error {
		if stage == "intent" {
			return stop
		}
		return nil
	})
	if !errors.Is(err, stop) {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(root, inputs[1].Path), []byte("external"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = Recover(context.Background(), root, db, map[string]ApplyIndex{"multi": apply}); !errors.Is(err, ErrRecoveryRequired) {
		t.Fatalf("应报告冲突: %v", err)
	}
	b, err := os.ReadFile(filepath.Join(root, inputs[0].Path))
	if err != nil || string(b) != "old" {
		t.Fatalf("不应修改第一个文件: %q %v", b, err)
	}
}

func TestSessionRejectsSQLiteSidecarSymlink(t *testing.T) {
	for _, name := range []string{"context.db-wal", "context.db-shm", "operation.json.new"} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			if err := os.Mkdir(filepath.Join(root, ".project"), 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(filepath.Join(t.TempDir(), "outside"), filepath.Join(root, ".project", name)); err != nil {
				t.Skip(err)
			}
			session, err := OpenSession(context.Background(), root, nil)
			if err == nil {
				session.Close()
				t.Fatal("应拒绝旁路文件符号链接")
			}
		})
	}
}

func TestFailedWriteLeavesNoJournal(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, ".project"), 0700); err != nil {
		t.Fatal(err)
	}
	db, err := Open(filepath.Join(root, ".project", "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	apply := func(context.Context, *sql.Tx, Operation) error { return nil }
	err = ApplyFile(context.Background(), root, db, "x", filepath.Join(".project", "missing", "file"), []byte("value"), json.RawMessage(`{}`), apply, nil)
	if err == nil {
		t.Fatal("写入不存在目录应失败")
	}
	if _, err = os.Stat(filepath.Join(root, ".project", "operation.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("失败后不应创建日志: %v", err)
	}
}
func TestUnknownRecoveryHandlerBlocksSession(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, ".project"), 0700); err != nil {
		t.Fatal(err)
	}
	db, err := Open(filepath.Join(root, ".project", "context.db"))
	if err != nil {
		t.Fatal(err)
	}
	stop := errors.New("stop")
	err = ApplyFile(context.Background(), root, db, "unknown", filepath.Join(".project", "file"), []byte("value"), json.RawMessage(`{}`), func(context.Context, *sql.Tx, Operation) error { return nil }, func(string) error { return stop })
	if !errors.Is(err, stop) {
		t.Fatal(err)
	}
	db.Close()
	session, err := OpenSession(context.Background(), root, nil)
	if err == nil {
		session.Close()
		t.Fatal("未知日志不能被忽略")
	}
	if !errors.Is(err, ErrRecoveryRequired) {
		t.Fatal(err)
	}
}

func TestReadOnlyDirectoryWriteFailure(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, ".project")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	db, err := Open(filepath.Join(dir, "db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	targetDir := filepath.Join(dir, "readonly")
	if err = os.Mkdir(targetDir, 0500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(targetDir, 0700)
	if f, e := os.OpenFile(filepath.Join(targetDir, "probe"), os.O_CREATE|os.O_WRONLY, 0600); e == nil {
		f.Close()
		t.Skip("当前用户可以绕过目录权限")
	}
	err = ApplyFile(context.Background(), root, db, "x", filepath.Join(".project", "readonly", "file"), []byte("value"), json.RawMessage(`{}`), func(context.Context, *sql.Tx, Operation) error { return nil }, nil)
	if err == nil {
		t.Fatal("只读目录写入应失败")
	}
	if _, err = os.Stat(filepath.Join(dir, "operation.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("失败后留下日志: %v", err)
	}
}
