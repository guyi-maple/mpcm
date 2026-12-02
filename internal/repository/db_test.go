package repository

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"testing/fstest"
	"time"
)

func TestOpenAndReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "context.db")
	for i := 0; i < 2; i++ {
		db, err := Open(path)
		if err != nil {
			t.Fatal(err)
		}
		var version, foreign int
		if err = db.QueryRow("SELECT MAX(version) FROM schema_migrations").Scan(&version); err != nil || version != 2 {
			t.Fatalf("version=%d err=%v", version, err)
		}
		if err = db.QueryRow("PRAGMA foreign_keys").Scan(&foreign); err != nil || foreign != 1 {
			t.Fatalf("foreign keys=%d err=%v", foreign, err)
		}
		db.Close()
	}
}
func TestMigrationRollback(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	files := fstest.MapFS{"migrations/001_good.sql": {Data: []byte("CREATE TABLE should_rollback (id INTEGER);")}, "migrations/002_bad.sql": {Data: []byte("INVALID SQL;")}}
	if err = migrate(context.Background(), db, files); err == nil {
		t.Fatal("expected migration failure")
	}
	var count int
	if err = db.QueryRow("SELECT count(*) FROM sqlite_master WHERE name='should_rollback'").Scan(&count); err != nil || count != 0 {
		t.Fatalf("rollback count=%d err=%v", count, err)
	}
}
func TestLockExclusion(t *testing.T) {
	root := t.TempDir()
	first, err := Acquire(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if second, err := Acquire(ctx, root); err == nil {
		second.Close()
		t.Fatal("second lock succeeded")
	}
}
func TestRejectNewerSchema(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("INSERT INTO schema_migrations VALUES (99, 'now')"); err != nil {
		t.Fatal(err)
	}
	db.Close()
	if db, err = Open(path); err == nil {
		db.Close()
		t.Fatal("accepted newer schema")
	}
}
