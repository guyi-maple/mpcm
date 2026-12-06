package gitcoordination

import (
	"context"
	"errors"
	"fmt"
	"mpcm/internal/core"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestLeaseRecovery(t *testing.T) {
	repo := filepath.Join(t.TempDir(), "repo.git")
	if out, err := exec.Command("git", "init", "--bare", repo).CombinedOutput(); err != nil {
		t.Fatalf("%s: %v", out, err)
	}
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	p := Provider{Repo: repo, Now: func() time.Time { return now }}
	ctx := context.Background()
	r, err := p.Acquire(ctx, "1", "agent", "session", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	now = now.Add(2 * time.Minute)
	expired, err := p.Get(ctx, "1")
	if err != nil || expired.State != "expired" {
		t.Fatalf("%+v %v", expired, err)
	}
	if _, err = p.Acquire(ctx, "1", "other", "other", time.Minute); !errors.Is(err, ErrConflict) {
		t.Fatalf("acquire expired: %v", err)
	}
	r, err = p.Renew(ctx, "1", "agent", "session", r.Generation, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	now = now.Add(2 * time.Minute)
	recovery, err := p.BeginRecovery(ctx, "1", r.SessionID, "operator", "stopped")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = p.Renew(ctx, "1", "agent", "session", r.Generation, time.Minute); !errors.Is(err, ErrConflict) {
		t.Fatalf("renew revoked: %v", err)
	}
	if _, err = p.CompleteRecovery(ctx, "1", recovery.Revision); err != nil {
		t.Fatal(err)
	}
	if _, err = p.Acquire(ctx, "1", "other", "new", time.Minute); err != nil {
		t.Fatal(err)
	}
}
func TestConcurrentAcquire(t *testing.T) {
	repo := filepath.Join(t.TempDir(), "repo.git")
	if err := exec.Command("git", "init", "--bare", repo).Run(); err != nil {
		t.Fatal(err)
	}
	p := Provider{Repo: repo}
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for _, s := range []string{"a", "b"} {
		wg.Add(1)
		go func(s string) {
			defer wg.Done()
			_, err := p.Acquire(context.Background(), "task", s, s, time.Minute)
			results <- err
		}(s)
	}
	wg.Wait()
	close(results)
	successes := 0
	for err := range results {
		if err == nil {
			successes++
		} else if !errors.Is(err, ErrConflict) {
			t.Fatal(err)
		}
	}
	if successes != 1 {
		t.Fatalf("successes: %d", successes)
	}
}

func TestWriteReservationAndRecovery(t *testing.T) {
	repo := filepath.Join(t.TempDir(), "repo.git")
	if err := exec.Command("git", "init", "--bare", repo).Run(); err != nil {
		t.Fatal(err)
	}
	p := Provider{Repo: repo}
	ctx := context.Background()
	r, err := p.Acquire(ctx, "x", "a", "secret", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = p.BeginWrite(ctx, "x", "wrong", r.Generation); !errors.Is(err, ErrConflict) {
		t.Fatalf("wrong credential: %v", err)
	}
	w, err := p.BeginWrite(ctx, "x", "secret", r.Generation)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = p.BeginWrite(ctx, "x", "secret", r.Generation); !errors.Is(err, ErrConflict) {
		t.Fatalf("concurrent write: %v", err)
	}
	if _, err = p.Release(ctx, "x", "a", "secret", r.Generation); !errors.Is(err, ErrConflict) {
		t.Fatalf("release during write: %v", err)
	}
	if _, err = p.EndWrite(ctx, "x", w.OperationID, false); err != nil {
		t.Fatal(err)
	}
	if _, err = p.Acquire(ctx, "x", "b", "other", time.Minute); !errors.Is(err, ErrConflict) {
		t.Fatalf("unknown write released: %v", err)
	}
	pending, err := p.Get(ctx, "x")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = p.CompleteRecovery(ctx, "x", pending.Revision); !errors.Is(err, ErrConflict) {
		t.Fatalf("unauthorized recovery: %v", err)
	}
	recovered, err := p.BeginRecovery(ctx, "x", r.SessionID, "operator", "checked agent stopped")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = p.CompleteRecovery(ctx, "x", recovered.Revision); err != nil {
		t.Fatal(err)
	}
	if _, err = p.Acquire(ctx, "x", "b", "other", time.Minute); err != nil {
		t.Fatal(err)
	}
}

func TestRenewDuringWriteAndExpiredReservation(t *testing.T) {
	repo := filepath.Join(t.TempDir(), "repo.git")
	if err := exec.Command("git", "init", "--bare", repo).Run(); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	p := Provider{Repo: repo, Now: func() time.Time { return now }}
	ctx := context.Background()
	lease, err := p.Acquire(ctx, "task", "agent", "secret", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	writing, err := p.BeginWrite(ctx, "task", "secret", lease.Generation)
	if err != nil {
		t.Fatal(err)
	}
	now = now.Add(2 * time.Minute)
	renewed, err := p.Renew(ctx, "task", "agent", "secret", lease.Generation, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if renewed.State != "writing" || renewed.OperationID != writing.OperationID {
		t.Fatalf("renew lost reservation: %+v", renewed)
	}
	if _, err = p.Acquire(ctx, "task", "other", "other", time.Minute); !errors.Is(err, ErrConflict) {
		t.Fatalf("write permitted another claim: %v", err)
	}
	if _, err = p.EndWrite(ctx, "task", writing.OperationID, true); err != nil {
		t.Fatal(err)
	}
	if _, err = p.BeginWrite(ctx, "task", "secret", lease.Generation+1); !errors.Is(err, ErrConflict) {
		t.Fatalf("wrong fence accepted: %v", err)
	}
}

func TestConcurrentIdenticalAcquire(t *testing.T) {
	repo := filepath.Join(t.TempDir(), "repo.git")
	if err := exec.Command("git", "init", "--bare", repo).Run(); err != nil {
		t.Fatal(err)
	}
	fixed := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	p := Provider{Repo: repo, Now: func() time.Time { return fixed }}
	var wg sync.WaitGroup
	start := make(chan struct{})
	results := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, err := p.Acquire(context.Background(), "task", "same-owner", "same-credential", time.Minute)
			results <- err
		}()
	}
	close(start)
	wg.Wait()
	close(results)
	success := 0
	for err := range results {
		if err == nil {
			success++
		} else if !errors.Is(err, ErrConflict) {
			t.Fatal(err)
		}
	}
	if success != 1 {
		t.Fatalf("successful acquisitions: %d", success)
	}
}

func TestRenewCompetesWithRecovery(t *testing.T) {
	repo := filepath.Join(t.TempDir(), "repo.git")
	if err := exec.Command("git", "init", "--bare", repo).Run(); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	p := Provider{Repo: repo, Now: func() time.Time { return now }}
	lease, err := p.Acquire(context.Background(), "task", "owner", "credential", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	now = now.Add(2 * time.Minute)
	start := make(chan struct{})
	results := make(chan error, 2)
	go func() {
		<-start
		_, err := p.Renew(context.Background(), "task", "owner", "credential", lease.Generation, time.Minute)
		results <- err
	}()
	go func() {
		<-start
		_, err := p.BeginRecovery(context.Background(), "task", lease.SessionID, "user", "stopped")
		results <- err
	}()
	close(start)
	success := 0
	for i := 0; i < 2; i++ {
		err := <-results
		if err == nil {
			success++
		} else if !errors.Is(err, ErrConflict) {
			t.Fatal(err)
		}
	}
	if success != 1 {
		t.Fatalf("expected one winner, got %d", success)
	}
}

func TestIterationArchiveLeaseExcludesConcurrentAttempts(t *testing.T) {
	repo := filepath.Join(t.TempDir(), "repo.git")
	if err := exec.Command("git", "init", "--bare", repo).Run(); err != nil {
		t.Fatal(err)
	}
	p := Provider{Repo: repo}
	ctx := context.Background()
	first, err := core.AcquireArchiveLock(ctx, p, "iteration", "first", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = core.AcquireArchiveLock(ctx, p, "iteration", "second", time.Minute); !errors.Is(err, ErrConflict) {
		t.Fatalf("second archive not excluded: %v", err)
	}
	if err = first.Renew(ctx, p, time.Minute); err != nil {
		t.Fatal(err)
	}
	if err = first.Release(ctx, p); err != nil {
		t.Fatal(err)
	}
	if _, err = core.AcquireArchiveLock(ctx, p, "iteration", "second", time.Minute); err != nil {
		t.Fatal(err)
	}
}

func TestIterationOperationFailureRetainsLease(t *testing.T) {
	repo := filepath.Join(t.TempDir(), "repo.git")
	if err := exec.Command("git", "init", "--bare", repo).Run(); err != nil {
		t.Fatal(err)
	}
	p := Provider{Repo: repo}
	ctx := context.Background()
	if err := core.WithIterationLock(ctx, p, "i", "worker", time.Minute, func() error { return errors.New("unknown result") }); err == nil {
		t.Fatal("failure lost")
	}
	if _, err := core.AcquireArchiveLock(ctx, p, "i", "other", time.Minute); !errors.Is(err, ErrConflict) {
		t.Fatalf("lease not retained: %v", err)
	}
}

func TestArchiveLeaseExpiryRequiresExplicitRecovery(t *testing.T) {
	repo := filepath.Join(t.TempDir(), "repo.git")
	if err := exec.Command("git", "init", "--bare", repo).Run(); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	p := Provider{Repo: repo, Now: func() time.Time { return now }}
	ctx := context.Background()
	lease, err := core.AcquireArchiveLock(ctx, p, "iteration", "worker", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	now = now.Add(2 * time.Minute)
	if _, err = core.AcquireArchiveLock(ctx, p, "iteration", "other", time.Minute); !errors.Is(err, ErrConflict) {
		t.Fatalf("expired lease automatically released: %v", err)
	}
	record, err := p.Get(ctx, lease.Key)
	if err != nil {
		t.Fatal(err)
	}
	recovery, err := p.BeginRecovery(ctx, lease.Key, record.SessionID, "operator", "confirmed stopped")
	if err != nil {
		t.Fatal(err)
	}
	if err = lease.Renew(ctx, p, time.Minute); !errors.Is(err, ErrConflict) {
		t.Fatalf("revoked lease renewed: %v", err)
	}
	if _, err = p.CompleteRecovery(ctx, lease.Key, recovery.Revision); err != nil {
		t.Fatal(err)
	}
	if _, err = core.AcquireArchiveLock(ctx, p, "iteration", "other", time.Minute); err != nil {
		t.Fatal(err)
	}
}

func TestIterationOperationConfirmedFailureReleasesLease(t *testing.T) {
	repo := filepath.Join(t.TempDir(), "repo.git")
	if err := exec.Command("git", "init", "--bare", repo).Run(); err != nil {
		t.Fatal(err)
	}
	p := Provider{Repo: repo}
	ctx := context.Background()
	err := core.WithIterationLock(ctx, p, "i", "worker", time.Minute, func() error { return fmt.Errorf("rejected: %w", core.ErrOperationNotApplied) })
	if !errors.Is(err, core.ErrOperationNotApplied) {
		t.Fatalf("unexpected error: %v", err)
	}
	if _, err = core.AcquireArchiveLock(ctx, p, "i", "other", time.Minute); err != nil {
		t.Fatalf("confirmed failure retained lock: %v", err)
	}
}
