package ones

import (
	"testing"
	"time"
)

func TestLeaseClaimAndRenew(t *testing.T) {
	now := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	lease, err := claimLease(nil, "agent", "sha256:123", time.Minute, now)
	if err != nil || lease.Version != 1 || lease.SessionID == "" {
		t.Fatalf("%+v %v", lease, err)
	}
	if _, err := claimLease(lease, "other", "hash", time.Minute, now); err == nil {
		t.Fatal("active lease claimed")
	}
	if _, err := renewLease(lease, "agent", "wrong", 1, time.Minute, now); err == nil {
		t.Fatal("wrong session accepted")
	}
	if _, err := renewLease(lease, "agent", lease.SessionID, 2, time.Minute, now); err == nil {
		t.Fatal("stale version accepted")
	}
	renewed, err := renewLease(lease, "agent", lease.SessionID, 1, time.Minute, now.Add(time.Second))
	if err != nil || renewed.Version != 2 || renewed.ContextHash != lease.ContextHash {
		t.Fatalf("%+v %v", renewed, err)
	}
	if _, err := renewLease(lease, "agent", lease.SessionID, 1, time.Minute, now.Add(time.Minute)); err == nil {
		t.Fatal("expired lease renewed")
	}
	reclaimed, err := claimLease(lease, "other", "hash", time.Minute, now.Add(time.Minute))
	if err != nil || reclaimed.Version != 2 {
		t.Fatalf("%+v %v", reclaimed, err)
	}
}
