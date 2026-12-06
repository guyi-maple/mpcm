package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"mpcm/internal/core"
	"mpcm/internal/testprovider"
	"path/filepath"
	"strings"
	"testing"
)

type cascadeHarness struct {
	t   *testing.T
	svc core.Service
}

func newCascadeHarness(t *testing.T) *cascadeHarness {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("MPCM_CONFIG", filepath.Join(dir, "config.yaml"))
	svc, err := testprovider.New(filepath.Join(dir, "state"))
	if err != nil {
		t.Fatal(err)
	}
	h := &cascadeHarness{t: t, svc: svc}
	h.ok("iteration", "create", "i", "--name", "test")
	h.ok("iteration", "current", "i")
	return h
}
func (h *cascadeHarness) run(args ...string) (int, string, string) {
	h.t.Helper()
	var out, errs bytes.Buffer
	code := ExecuteWithService(args, strings.NewReader(""), &out, &errs, h.svc)
	return code, out.String(), errs.String()
}
func (h *cascadeHarness) ok(args ...string) string {
	h.t.Helper()
	c, o, e := h.run(args...)
	if c != 0 {
		h.t.Fatalf("%v: %s %s", args, o, e)
	}
	return o
}

type cascadeLease struct {
	Credential string `json:"credential"`
	Fence      uint64 `json:"fence"`
}

func (h *cascadeHarness) claim(id string) cascadeLease {
	h.t.Helper()
	var l cascadeLease
	if err := json.Unmarshal([]byte(h.ok("task", "lease", "claim", id, "--owner", "agent", "--formt-json")), &l); err != nil {
		h.t.Fatal(err)
	}
	return l
}
func (h *cascadeHarness) trans(id, from, to, ver string, l cascadeLease) (int, string, string) {
	return h.run("task", "transition", id, "--actor", "agent", "--credential", l.Credential, "--fence", fmt.Sprint(l.Fence), "--version", ver, "--from", from, "--to", to, "--formt-json")
}
func (h *cascadeHarness) complete(id string) (int, string, string) {
	h.t.Helper()
	l := h.claim(id)
	if c, _, e := h.trans(id, "todo", "doing", "1", l); c != 0 {
		h.t.Fatal(e)
	}
	return h.trans(id, "doing", "done", "2", l)
}
func (h *cascadeHarness) status(id string) string {
	h.t.Helper()
	v, e := h.svc.Tasks.Get(context.Background(), id)
	if e != nil {
		h.t.Fatal(e)
	}
	return v.Status
}
func TestCascadeMultipleLevelsAndSiblings(t *testing.T) {
	h := newCascadeHarness(t)
	h.ok("task", "create", "--title", "root")
	h.ok("task", "create", "--title", "branch", "--parent", "1")
	h.ok("task", "create", "--title", "leaf", "--parent", "2")
	h.ok("task", "create", "--title", "sibling", "--parent", "1")
	c, o, e := h.complete("3")
	if c != 0 || h.status("2") != "done" || h.status("1") != "todo" || !strings.Contains(o, `"auto_completed"`) {
		t.Fatalf("%d %s %s", c, o, e)
	}
	c, o, e = h.complete("4")
	if c != 0 || h.status("1") != "done" || !strings.Contains(o, `"id":"1"`) {
		t.Fatalf("%d %s %s", c, o, e)
	}
	rec, err := h.svc.Coordination.Get(context.Background(), "1")
	if err != nil || rec.State != "available" {
		t.Fatalf("%+v %v", rec, err)
	}
}
func TestCascadeLeaseConflictAndRetry(t *testing.T) {
	h := newCascadeHarness(t)
	h.ok("task", "create", "--title", "root")
	h.ok("task", "create", "--title", "child", "--parent", "1")
	parent := h.claim("1")
	c, o, e := h.complete("2")
	if c == 0 || !strings.Contains(e, "already leased") || !strings.Contains(o, `"status":"done"`) || h.status("1") != "todo" {
		t.Fatalf("%d %s %s", c, o, e)
	}
	h.ok("task", "lease", "release", "1", "--owner", "agent", "--credential", parent.Credential, "--fence", fmt.Sprint(parent.Fence))
	h.ok("task", "cascade", "2", "--actor", "agent", "--formt-json")
	if h.status("1") != "done" {
		t.Fatal("parent not completed")
	}
}

type uncertainParentProvider struct {
	core.TaskProvider
	core.TaskChildrenProvider
	core.TaskCompletionProvider
}

func (p uncertainParentProvider) UpdateStatus(ctx context.Context, tr core.Transition) (core.Task, error) {
	v, err := p.TaskProvider.UpdateStatus(ctx, tr)
	if err == nil && tr.TaskID == "1" {
		return core.Task{}, errors.New("simulated lost response")
	}
	return v, err
}
func TestCascadeUnknownWriteReturnsRecoveryCredential(t *testing.T) {
	h := newCascadeHarness(t)
	h.ok("task", "create", "--title", "root")
	h.ok("task", "create", "--title", "child", "--parent", "1")
	original := h.svc.Tasks
	h.svc.Tasks = uncertainParentProvider{original, original.(core.TaskChildrenProvider), original.(core.TaskCompletionProvider)}
	c, out, e := h.complete("2")
	var v struct {
		Recovery *cascadeRecovery `json:"recovery"`
	}
	if c == 0 || json.Unmarshal([]byte(out), &v) != nil || v.Recovery == nil || v.Recovery.Credential == "" || v.Recovery.Fence == 0 || !strings.Contains(e, "reconciliation") {
		t.Fatalf("code %d, output %q, err %q", c, out, e)
	}
	if h.status("2") != "done" || h.status("1") != "doing" {
		t.Fatal("actual task states not preserved")
	}
	rec, err := h.svc.Coordination.Get(context.Background(), "1")
	if err != nil || rec.State != "recovery_required" {
		t.Fatalf("%+v %v", rec, err)
	}
}

func TestCascadeChecksBackendChildrenOutsideLocalIteration(t *testing.T) {
	h := newCascadeHarness(t)
	h.ok("task", "create", "--title", "root")
	h.ok("task", "create", "--title", "child", "--parent", "1")
	if _, err := h.svc.Tasks.Create(context.Background(), core.Task{Title: "unsynchronized sibling", ParentID: "1"}); err != nil {
		t.Fatal(err)
	}
	c, out, e := h.complete("2")
	if c != 0 || h.status("1") != "todo" {
		t.Fatalf("code=%d output=%s err=%s", c, out, e)
	}
}
func TestCascadeAlreadyDoingParent(t *testing.T) {
	h := newCascadeHarness(t)
	h.ok("task", "create", "--title", "root")
	h.ok("task", "create", "--title", "child", "--parent", "1")
	lease := h.claim("1")
	if c, _, e := h.trans("1", "todo", "doing", "1", lease); c != 0 {
		t.Fatal(e)
	}
	h.ok("task", "lease", "release", "1", "--owner", "agent", "--credential", lease.Credential, "--fence", fmt.Sprint(lease.Fence))
	if c, o, e := h.complete("2"); c != 0 || h.status("1") != "done" {
		t.Fatalf("%d %s %s", c, o, e)
	}
}

type rejectedParentProvider struct {
	core.TaskProvider
	core.TaskChildrenProvider
	core.TaskCompletionProvider
}

func (p rejectedParentProvider) UpdateStatus(ctx context.Context, tr core.Transition) (core.Task, error) {
	if tr.TaskID == "1" && tr.To == "done" {
		return core.Task{}, core.NotApplied(errors.New("workflow not available"))
	}
	return p.TaskProvider.UpdateStatus(ctx, tr)
}
func TestCascadeKnownFailureReleasesParentLeaseAndCanResume(t *testing.T) {
	h := newCascadeHarness(t)
	h.ok("task", "create", "--title", "root")
	h.ok("task", "create", "--title", "child", "--parent", "1")
	original := h.svc.Tasks
	h.svc.Tasks = rejectedParentProvider{original, original.(core.TaskChildrenProvider), original.(core.TaskCompletionProvider)}
	c, out, e := h.complete("2")
	if c == 0 || !strings.Contains(e, "workflow not available") || h.status("1") != "doing" || strings.Contains(out, `"recovery"`) {
		t.Fatalf("code=%d out=%s err=%s", c, out, e)
	}
	rec, err := h.svc.Coordination.Get(context.Background(), "1")
	if err != nil || rec.State != "available" {
		t.Fatalf("%+v %v", rec, err)
	}
	h.svc.Tasks = original
	h.ok("task", "cascade", "2", "--actor", "agent")
	if h.status("1") != "done" {
		t.Fatal("parent not resumed")
	}
}
