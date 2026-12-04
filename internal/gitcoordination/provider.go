// Package gitcoordination stores durable lease records in a shared Git repository.
// All clients must access the same repository; local clones do not coordinate.
package gitcoordination

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"mpcm/internal/core"
)

var ErrConflict = errors.New("lease conflict")

type Record = core.LeaseRecord

var _ core.CoordinationProvider = Provider{}

type Provider struct {
	Repo string
	Now  func() time.Time
}

func (p Provider) now() time.Time {
	if p.Now != nil {
		return p.Now().UTC()
	}
	return time.Now().UTC()
}
func ref(id string) string {
	h := sha256.Sum256([]byte(id))
	return "refs/mpcm/tasks/" + hex.EncodeToString(h[:])
}
func (p Provider) git(ctx context.Context, input string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"--git-dir", p.Repo}, args...)...)
	cmd.Stdin = strings.NewReader(input)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(string(out)))
	}
	return strings.TrimSpace(string(out)), nil
}
func (p Provider) Get(ctx context.Context, id string) (Record, error) {
	if id == "" {
		return Record{}, errors.New("task ID required")
	}
	cmd := exec.CommandContext(ctx, "git", "--git-dir", p.Repo, "rev-parse", "--verify", "--quiet", ref(id))
	out, err := cmd.Output()
	if err != nil {
		var e *exec.ExitError
		if errors.As(err, &e) && e.ExitCode() == 1 {
			return Record{TaskID: id, State: "available"}, nil
		}
		return Record{}, fmt.Errorf("read ref: %w", err)
	}
	oid := strings.TrimSpace(string(out))
	raw, err := p.git(ctx, "", "show", oid+":record.json")
	if err != nil {
		return Record{}, err
	}
	var r Record
	if err = json.Unmarshal([]byte(raw), &r); err != nil {
		return r, err
	}
	if r.TaskID != id {
		return r, errors.New("task ID mismatch")
	}
	r.Revision = oid
	if r.State == "active" && !p.now().Before(r.ExpiresAt) {
		r.State = "expired"
	}
	return r, nil
}
func (p Provider) save(ctx context.Context, r Record) (Record, error) {
	old := r.Revision
	r.Revision = ""
	b, err := json.Marshal(r)
	if err != nil {
		return r, err
	}
	blob, err := p.git(ctx, string(b), "hash-object", "-w", "--stdin")
	if err != nil {
		return r, err
	}
	tree, err := p.git(ctx, "100644 blob "+blob+"\trecord.json\n", "mktree")
	if err != nil {
		return r, err
	}
	args := []string{"-c", "user.name=mpcm", "-c", "user.email=mpcm@localhost", "commit-tree", tree}
	if old != "" {
		args = append(args, "-p", old)
	}
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return r, err
	}
	oid, err := p.git(ctx, "mpcm lease update "+hex.EncodeToString(nonce[:])+"\n", args...)
	if err != nil {
		return r, err
	}
	expected := old
	if expected == "" {
		expected = strings.Repeat("0", len(oid))
	}
	if _, err = p.git(ctx, "", "update-ref", ref(r.TaskID), oid, expected); err != nil {
		// A terminated Git process can have updated the ref before its result
		// was observed. Inspect it before classifying the outcome.
		current, readErr := p.Get(context.WithoutCancel(ctx), r.TaskID)
		if readErr != nil {
			return r, fmt.Errorf("update ref result unknown: %w", errors.Join(err, readErr))
		}
		if current.Revision == oid {
			r.Revision = oid
			return r, nil
		}
		if current.Revision != old {
			// A later CAS may already have advanced past our commit. In that
			// case our update did succeed, despite the lost command result.
			if current.Revision != "" {
				cmd := exec.CommandContext(context.WithoutCancel(ctx), "git", "--git-dir", p.Repo, "merge-base", "--is-ancestor", oid, current.Revision)
				ancestorErr := cmd.Run()
				if ancestorErr == nil {
					r.Revision = oid
					return r, nil
				}
				var exitErr *exec.ExitError
				if !errors.As(ancestorErr, &exitErr) || exitErr.ExitCode() != 1 {
					return r, fmt.Errorf("update ref result unknown: %w", errors.Join(err, ancestorErr))
				}
			}
			return r, fmt.Errorf("%w: %v", ErrConflict, err)
		}
		return r, fmt.Errorf("update ref failed: %w", err)
	}
	r.Revision = oid
	return r, nil
}
func (p Provider) Acquire(ctx context.Context, id, owner, session string, ttl time.Duration) (Record, error) {
	if owner == "" || session == "" || ttl <= 0 {
		return Record{}, errors.New("owner, session and positive TTL required")
	}
	r, e := p.Get(ctx, id)
	if e != nil {
		return r, e
	}
	if r.State != "available" {
		return r, ErrConflict
	}
	r.State = "active"
	r.Owner = owner
	r.SessionID = secretHash(session)
	r.CredentialHash = secretHash(session)
	r.Generation++
	r.RecoveryActor = ""
	r.RecoveryReason = ""
	r.RecoveryAt = time.Time{}
	r.OperationID = ""
	r.ExpiresAt = p.now().Add(ttl)
	return p.save(ctx, r)
}
func (p Provider) Renew(ctx context.Context, id, owner, session string, generation uint64, ttl time.Duration) (Record, error) {
	if ttl <= 0 {
		return Record{}, errors.New("positive TTL required")
	}
	r, e := p.Get(ctx, id)
	if e != nil {
		return r, e
	}
	if (r.State != "active" && r.State != "expired" && r.State != "writing") || r.Owner != owner || !validSecret(r.CredentialHash, session) || r.Generation != generation {
		return r, ErrConflict
	}
	if r.State != "writing" {
		r.State = "active"
	}
	r.ExpiresAt = p.now().Add(ttl)
	return p.save(ctx, r)
}
func (p Provider) Release(ctx context.Context, id, owner, session string, generation uint64) (Record, error) {
	r, e := p.Get(ctx, id)
	if e != nil {
		return r, e
	}
	if r.State != "active" || r.Owner != owner || !validSecret(r.CredentialHash, session) || r.Generation != generation {
		return r, ErrConflict
	}
	r.State = "available"
	r.Owner = ""
	r.SessionID = ""
	r.CredentialHash = ""
	r.ExpiresAt = time.Time{}
	return p.save(ctx, r)
}
func (p Provider) BeginRecovery(ctx context.Context, id, session, actor, reason string) (Record, error) {
	if session == "" || actor == "" || reason == "" {
		return Record{}, errors.New("session, actor and reason required")
	}
	r, e := p.Get(ctx, id)
	if e != nil {
		return r, e
	}
	if (r.State != "expired" && !(r.State == "writing" && !p.now().Before(r.ExpiresAt)) && !(r.State == "recovery_required" && r.RecoveryActor == "")) || r.SessionID != session {
		return r, ErrConflict
	}
	r.State = "recovery_required"
	r.Generation++
	r.RecoveryActor = actor
	r.RecoveryReason = reason
	r.RecoveryAt = p.now()
	return p.save(ctx, r)
}

// CompleteRecovery must only be called after the caller has verified that all
// previous backend writes have finished and reconciled the task state.
func (p Provider) CompleteRecovery(ctx context.Context, id, revision string) (Record, error) {
	r, e := p.Get(ctx, id)
	if e != nil {
		return r, e
	}
	if r.State != "recovery_required" || r.RecoveryActor == "" || r.Revision != revision {
		return r, ErrConflict
	}
	r.State = "available"
	r.Owner = ""
	r.SessionID = ""
	r.CredentialHash = ""
	r.OperationID = ""
	r.ExpiresAt = time.Time{}
	return p.save(ctx, r)
}

func secretHash(secret string) string {
	h := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(h[:])
}
func validSecret(hash, secret string) bool {
	return secret != "" && subtle.ConstantTimeCompare([]byte(hash), []byte(secretHash(secret))) == 1
}
func (p Provider) BeginWrite(ctx context.Context, id, credential string, generation uint64) (Record, error) {
	r, err := p.Get(ctx, id)
	if err != nil {
		return r, err
	}
	if r.State != "active" || r.Generation != generation || !validSecret(r.CredentialHash, credential) {
		return r, ErrConflict
	}
	var b [16]byte
	if _, err = rand.Read(b[:]); err != nil {
		return r, err
	}
	r.OperationID = hex.EncodeToString(b[:])
	r.State = "writing"
	return p.save(ctx, r)
}
func (p Provider) EndWrite(ctx context.Context, id, operation string, success bool) (Record, error) {
	// A concurrent renewal can change the ref without changing this reservation.
	for {
		r, err := p.Get(ctx, id)
		if err != nil {
			return r, err
		}
		if r.State != "writing" || operation == "" || r.OperationID != operation {
			return r, ErrConflict
		}
		if success {
			r.State = "active"
			r.OperationID = ""
		} else {
			r.State = "recovery_required"
		}
		r, err = p.save(ctx, r)
		if !errors.Is(err, ErrConflict) {
			return r, err
		}
		if err = ctx.Err(); err != nil {
			return Record{}, err
		}
	}
}
