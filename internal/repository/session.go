package repository

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
)

// Session 将锁和数据库连接的生命周期绑定，防止读到恢复中的状态。
// 所有工作区读写都应通过此入口进行，直至 Close 才释放锁。
type Session struct {
	DB   *sql.DB
	lock *Lock
}

// OpenSession 先加锁，再打开数据库并恢复上次中断的操作。
func OpenSession(ctx context.Context, root string, handlers map[string]ApplyIndex) (*Session, error) {
	lock, err := Acquire(ctx, root)
	if err != nil {
		return nil, err
	}
	// SQLite 会自行打开旁路文件；先拒绝这些路径中的符号链接。
	for _, name := range []string{"context.db-wal", "context.db-shm", "operation.json.new"} {
		if _, err = safePath(root, filepath.Join(".project", name)); err != nil {
			_ = lock.Close()
			return nil, err
		}
	}
	dbPath, err := safePath(root, filepath.Join(".project", "context.db"))
	if err != nil {
		_ = lock.Close()
		return nil, err
	}
	db, err := Open(dbPath)
	if err != nil {
		_ = lock.Close()
		return nil, err
	}
	if err = Recover(ctx, root, db, handlers); err != nil {
		_ = db.Close()
		_ = lock.Close()
		return nil, err
	}
	return &Session{DB: db, lock: lock}, nil
}

// Close 先关闭数据库，再释放工作区锁。
func (s *Session) Close() error { return errors.Join(s.DB.Close(), s.lock.Close()) }
