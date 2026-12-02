package application

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"mpcm/internal/repository"
	"os"
	"os/exec"
	"sync"
	"testing"
	"time"
)

func TestClaimConcurrencyAndDependencies(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	p := []byte("schemaVersion: 1\nid: demo\nname: Demo\nobjective: Build\ntechnology: {}\nconstraints: []\nmodules:\n  - id: core\n    name: Core\n    dependencies: []\n")
	if _, err := Init(ctx, root, p); err != nil {
		t.Fatal(err)
	}
	tasks := []byte("schemaVersion: 1\nmoduleId: core\ntasks:\n  - id: A\n    title: A\n    description: A\n    dependencies: [B]\n    designRefs: []\n    acceptanceCriteria: []\n  - id: B\n    title: B\n    description: B\n    designRefs: []\n    acceptanceCriteria: []\n")
	if err := ImportModule(ctx, root, "core", []byte("# 设计\n"), tasks); err != nil {
		t.Fatal(err)
	}
	if _, err := Claim(ctx, root, "A", "agent", time.Minute); !errors.Is(err, ErrNotReady) {
		t.Fatalf("依赖应阻塞: %v", err)
	}
	next, err := NextTasks(ctx, root, "core", 1)
	if err != nil || len(next.Items) != 1 || next.Items[0].ID != "B" || next.BlockedReasons["dependencies"] != 1 {
		t.Fatalf("下一任务: %+v %v", next, err)
	}
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for _, actor := range []string{"one", "two"} {
		wg.Add(1)
		go func(a string) { defer wg.Done(); _, e := Claim(ctx, root, "B", a, time.Minute); errs <- e }(actor)
	}
	wg.Wait()
	close(errs)
	success, conflicts := 0, 0
	for e := range errs {
		if e == nil {
			success++
		} else if errors.Is(e, ErrLeaseConflict) {
			conflicts++
		} else {
			t.Fatal(e)
		}
	}
	if success != 1 || conflicts != 1 {
		t.Fatalf("成功 %d 冲突 %d", success, conflicts)
	}
	d, err := GetTask(ctx, root, "B")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = Renew(ctx, root, "B", d.Owner.String, 1, time.Minute); !errors.Is(err, ErrConflict) {
		t.Fatalf("应拒绝旧版本: %v", err)
	}
	if _, err = Renew(ctx, root, "B", d.Owner.String, 2, time.Minute); err != nil {
		t.Fatal(err)
	}
	if _, err = RecoverTask(ctx, root, "B", "other", "recovery"); !errors.Is(err, ErrLeaseConflict) {
		t.Fatalf("不应回收有效租约: %v", err)
	}
}

func TestEvidenceAndAtomicUpdates(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	p := []byte("schemaVersion: 1\nid: demo\nname: Demo\nobjective: Build\ntechnology: {}\nconstraints: []\nmodules:\n  - id: core\n    name: Core\n    dependencies: []\n")
	if _, err := Init(ctx, root, p); err != nil {
		t.Fatal(err)
	}
	tasks := []byte("schemaVersion: 1\nmoduleId: core\ntasks:\n  - id: A\n    title: A\n    description: A\n    designRefs: []\n    acceptanceCriteria: [tests pass]\n  - id: B\n    title: B\n    description: B\n    designRefs: []\n    acceptanceCriteria: []\n")
	if err := ImportModule(ctx, root, "core", []byte("# Design\n"), tasks); err != nil {
		t.Fatal(err)
	}
	claim, err := Claim(ctx, root, "A", "agent", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = UpdateTasks(ctx, root, []UpdateRequest{{ID: "A", Status: "review", Version: 2, Actor: "agent"}}); err == nil {
		t.Fatal("缺少证据应失败")
	}
	evidence := []byte("schemaVersion: 1\ncontextHash: " + claim.ContextHash + "\ncodeRevision: abc\nchecks:\n  - criterion: tests pass\n    passed: true\n    evidence: verified\ntests:\n  - command: go test ./...\n    exitCode: 0\n    summary: passed\n")
	if _, err = UpdateTasks(ctx, root, []UpdateRequest{{ID: "A", Status: "review", Version: 2, Actor: "agent", Evidence: evidence}, {ID: "B", Status: "completed", Version: 1, Actor: "agent"}}); err == nil {
		t.Fatal("无效批次应回滚")
	}
	d, err := GetTask(ctx, root, "A")
	if err != nil || d.Version != 2 || d.Status != "running" {
		t.Fatalf("回滚失败: %+v %v", d, err)
	}
	if _, err = UpdateTasks(ctx, root, []UpdateRequest{{ID: "A", Status: "review", Version: 2, Actor: "agent", Evidence: evidence}}); err != nil {
		t.Fatal(err)
	}
	if _, err = UpdateTasks(ctx, root, []UpdateRequest{{ID: "A", Status: "running", Version: 3, Actor: "agent"}}); err != nil {
		t.Fatal(err)
	}
	if _, err = UpdateTasks(ctx, root, []UpdateRequest{{ID: "A", Status: "review", Version: 4, Actor: "agent", Evidence: evidence}}); err != nil {
		t.Fatal(err)
	}
	if _, err = UpdateTasks(ctx, root, []UpdateRequest{{ID: "A", Status: "completed", Version: 5, Actor: "agent"}}); err != nil {
		t.Fatal(err)
	}
	if _, err = UpdateTasks(ctx, root, []UpdateRequest{{ID: "A", Status: "pending", Version: 6, Actor: "agent"}}); err == nil {
		t.Fatal("重开必须提供原因")
	}
	if _, err = UpdateTasks(ctx, root, []UpdateRequest{{ID: "A", Status: "pending", Version: 6, Actor: "agent", Reason: "rework"}}); err != nil {
		t.Fatal(err)
	}
}

// 子进程使用同一个数据库和工作区文件锁，验证进程间互斥。
func TestClaimAcrossProcesses(t *testing.T) {
	if root := os.Getenv("PCM_CLAIM_ROOT"); root != "" {
		_, err := Claim(context.Background(), root, "T", os.Getenv("PCM_CLAIM_ACTOR"), time.Minute)
		if err == nil {
			os.Exit(0)
		}
		if errors.Is(err, ErrLeaseConflict) {
			os.Exit(4)
		}
		fmt.Fprintln(os.Stderr, err)
		os.Exit(9)
	}
	ctx := context.Background()
	root := t.TempDir()
	project := []byte("schemaVersion: 1\nid: test\nname: Test\nobjective: Test\ntechnology: {}\nconstraints: []\nmodules:\n  - id: core\n    name: Core\n    dependencies: []\n")
	if _, err := Init(ctx, root, project); err != nil {
		t.Fatal(err)
	}
	tasks := []byte("schemaVersion: 1\nmoduleId: core\ntasks:\n  - id: T\n    title: Test\n    description: Test\n    designRefs: []\n    acceptanceCriteria: []\n")
	if err := ImportModule(ctx, root, "core", []byte("# Design\n"), tasks); err != nil {
		t.Fatal(err)
	}
	cmds := make([]*exec.Cmd, 2)
	for i := range cmds {
		cmds[i] = exec.Command(os.Args[0], "-test.run=^TestClaimAcrossProcesses$")
		cmds[i].Env = append(os.Environ(), "PCM_CLAIM_ROOT="+root, fmt.Sprintf("PCM_CLAIM_ACTOR=agent-%d", i))
		if err := cmds[i].Start(); err != nil {
			t.Fatal(err)
		}
	}
	success, conflict := 0, 0
	for _, cmd := range cmds {
		err := cmd.Wait()
		if err == nil {
			success++
			continue
		}
		var exit *exec.ExitError
		if errors.As(err, &exit) && exit.ExitCode() == 4 {
			conflict++
		} else {
			t.Fatalf("子进程: %v", err)
		}
	}
	if success != 1 || conflict != 1 {
		t.Fatalf("成功 %d 冲突 %d", success, conflict)
	}
}
func TestRecoverExpiredLease(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	project := []byte("schemaVersion: 1\nid: test\nname: Test\nobjective: Test\ntechnology: {}\nconstraints: []\nmodules:\n  - id: core\n    name: Core\n    dependencies: []\n")
	if _, err := Init(ctx, root, project); err != nil {
		t.Fatal(err)
	}
	tasks := []byte("schemaVersion: 1\nmoduleId: core\ntasks:\n  - id: T\n    title: Test\n    description: Test\n    designRefs: []\n    acceptanceCriteria: []\n")
	if err := ImportModule(ctx, root, "core", []byte("# Design\n"), tasks); err != nil {
		t.Fatal(err)
	}
	if _, err := Claim(ctx, root, "T", "a", time.Nanosecond); err != nil {
		t.Fatal(err)
	}
	result, err := RecoverTask(ctx, root, "T", "maintainer", "agent stopped")
	if err != nil || result.Status != "pending" || result.Version != 3 {
		t.Fatalf("回收: %+v %v", result, err)
	}
}

func TestBlockedRetryAndIllegalTransitions(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	p := []byte("schemaVersion: 1\nid: demo\nname: Demo\nobjective: Build\ntechnology: {}\nconstraints: []\nmodules:\n  - id: core\n    name: Core\n    dependencies: []\n")
	if _, err := Init(ctx, root, p); err != nil {
		t.Fatal(err)
	}
	tasks := []byte("schemaVersion: 1\nmoduleId: core\ntasks:\n  - id: T\n    title: T\n    description: T\n    designRefs: []\n    acceptanceCriteria: []\n")
	if err := ImportModule(ctx, root, "core", []byte("# D\n"), tasks); err != nil {
		t.Fatal(err)
	}
	if _, err := UpdateTasks(ctx, root, []UpdateRequest{{ID: "T", Status: "running", Version: 1, Actor: "a"}}); !errors.Is(err, ErrInvalidTransition) {
		t.Fatalf("不应绕过 claim: %v", err)
	}
	if _, err := Claim(ctx, root, "T", "a", time.Minute); err != nil {
		t.Fatal(err)
	}
	if _, err := UpdateTasks(ctx, root, []UpdateRequest{{ID: "T", Status: "blocked", Version: 2, Actor: "a"}}); err == nil {
		t.Fatal("blocked 需要原因")
	}
	if _, err := UpdateTasks(ctx, root, []UpdateRequest{{ID: "T", Status: "blocked", Version: 2, Actor: "a", Reason: "waiting"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := UpdateTasks(ctx, root, []UpdateRequest{{ID: "T", Status: "pending", Version: 3, Actor: "a"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := Claim(ctx, root, "T", "a", time.Minute); err != nil {
		t.Fatal(err)
	}
	if _, err := UpdateTasks(ctx, root, []UpdateRequest{{ID: "T", Status: "failed", Version: 5, Actor: "a", Reason: "failure"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := UpdateTasks(ctx, root, []UpdateRequest{{ID: "T", Status: "pending", Version: 6, Actor: "a"}}); err != nil {
		t.Fatal(err)
	}
}

func TestDesignChangeBlocksReview(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	p := []byte("schemaVersion: 1\nid: demo\nname: Demo\nobjective: Build\ntechnology: {}\nconstraints: []\nmodules:\n  - id: core\n    name: Core\n    dependencies: []\n")
	if _, err := Init(ctx, root, p); err != nil {
		t.Fatal(err)
	}
	tasks := []byte("schemaVersion: 1\nmoduleId: core\ntasks:\n  - id: T\n    title: T\n    description: T\n    designRefs: []\n    acceptanceCriteria: []\n")
	if err := ImportModule(ctx, root, "core", []byte("# D\n"), tasks); err != nil {
		t.Fatal(err)
	}
	claim, err := Claim(ctx, root, "T", "a", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	changed := bytes.Replace(p, []byte("objective: Build"), []byte("objective: Changed"), 1)
	if _, err = UpdateProject(ctx, root, changed, ProjectHash(p)); err != nil {
		t.Fatal(err)
	}
	evidence := []byte("schemaVersion: 1\ncontextHash: " + claim.ContextHash + "\ncodeRevision: rev\nchecks: []\ntests:\n  - command: go test\n    exitCode: 0\n    summary: ok\n")
	if _, err = UpdateTasks(ctx, root, []UpdateRequest{{ID: "T", Status: "review", Version: 2, Actor: "a", Evidence: evidence}}); !errors.Is(err, ErrConflict) {
		t.Fatalf("设计变更应拒绝: %v", err)
	}
}

func TestReopenBlocksClaimedDownstream(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	project := []byte("schemaVersion: 1\nid: demo\nname: Demo\nobjective: Build\ntechnology: {}\nconstraints: []\nmodules:\n  - id: core\n    name: Core\n    dependencies: []\n")
	if _, err := Init(ctx, root, project); err != nil {
		t.Fatal(err)
	}
	tasks := []byte("schemaVersion: 1\nmoduleId: core\ntasks:\n  - id: A\n    title: A\n    description: A\n    designRefs: []\n    acceptanceCriteria: []\n  - id: B\n    title: B\n    description: B\n    dependencies: [A]\n    designRefs: []\n    acceptanceCriteria: []\n")
	if err := ImportModule(ctx, root, "core", []byte("# Design\n"), tasks); err != nil {
		t.Fatal(err)
	}
	a, err := Claim(ctx, root, "A", "a", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	evidence := []byte("schemaVersion: 1\ncontextHash: " + a.ContextHash + "\ncodeRevision: revision\nchecks: []\ntests:\n  - command: go test\n    exitCode: 0\n    summary: passed\n")
	if _, err = UpdateTasks(ctx, root, []UpdateRequest{{ID: "A", Status: "review", Version: 2, Actor: "a", Evidence: evidence}}); err != nil {
		t.Fatal(err)
	}
	if _, err = UpdateTasks(ctx, root, []UpdateRequest{{ID: "A", Status: "completed", Version: 3, Actor: "a"}}); err != nil {
		t.Fatal(err)
	}
	if _, err = Claim(ctx, root, "B", "b", time.Minute); err != nil {
		t.Fatal(err)
	}
	if _, err = UpdateTasks(ctx, root, []UpdateRequest{{ID: "A", Status: "pending", Version: 4, Actor: "a", Reason: "rework"}}); !errors.Is(err, ErrNotReady) {
		t.Fatalf("下游已领取应拒绝重开: %v", err)
	}
	// 批量操作按最终状态检查，先重开上游也可同时显式释放下游。
	if _, err = UpdateTasks(ctx, root, []UpdateRequest{{ID: "A", Status: "pending", Version: 4, Actor: "a", Reason: "rework"}, {ID: "B", Status: "pending", Version: 2, Actor: "b", Reason: "release"}}); err != nil {
		t.Fatal(err)
	}
	b, err := GetTask(ctx, root, "B")
	if err != nil || b.Status != "pending" {
		t.Fatalf("下游状态: %+v %v", b, err)
	}
	if _, err = Claim(ctx, root, "B", "b", time.Minute); !errors.Is(err, ErrNotReady) {
		t.Fatalf("上游重开后下游应阻塞: %v", err)
	}
}

func TestFailedEvidenceCannotComplete(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	p := []byte("schemaVersion: 1\nid: demo\nname: Demo\nobjective: Build\ntechnology: {}\nconstraints: []\nmodules:\n  - id: core\n    name: Core\n    dependencies: []\n")
	if _, err := Init(ctx, root, p); err != nil {
		t.Fatal(err)
	}
	tasks := []byte("schemaVersion: 1\nmoduleId: core\ntasks:\n  - id: T\n    title: T\n    description: T\n    designRefs: []\n    acceptanceCriteria: [works]\n")
	if err := ImportModule(ctx, root, "core", []byte("# D\n"), tasks); err != nil {
		t.Fatal(err)
	}
	claim, err := Claim(ctx, root, "T", "a", time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	evidence := []byte("schemaVersion: 1\ncontextHash: " + claim.ContextHash + "\ncodeRevision: rev\nchecks:\n  - criterion: works\n    passed: false\n    evidence: failed\ntests:\n  - command: go test\n    exitCode: 1\n    summary: failed\n")
	if _, err = UpdateTasks(ctx, root, []UpdateRequest{{ID: "T", Status: "review", Version: 2, Actor: "a", Evidence: evidence}}); err != nil {
		t.Fatal(err)
	}
	if _, err = UpdateTasks(ctx, root, []UpdateRequest{{ID: "T", Status: "completed", Version: 3, Actor: "a"}}); !errors.Is(err, ErrNotReady) {
		t.Fatalf("失败证据不得完成: %v", err)
	}
}

func TestExpiredReviewCanCompleteOrRework(t *testing.T) {
	for _, transition := range []string{"completed", "running"} {
		t.Run(transition, func(t *testing.T) {
			ctx := context.Background()
			root := t.TempDir()
			p := []byte("schemaVersion: 1\nid: demo\nname: Demo\nobjective: Build\ntechnology: {}\nconstraints: []\nmodules:\n  - id: core\n    name: Core\n    dependencies: []\n")
			if _, err := Init(ctx, root, p); err != nil {
				t.Fatal(err)
			}
			tasks := []byte("schemaVersion: 1\nmoduleId: core\ntasks:\n  - id: T\n    title: T\n    description: T\n    designRefs: []\n    acceptanceCriteria: []\n")
			if err := ImportModule(ctx, root, "core", []byte("# D\n"), tasks); err != nil {
				t.Fatal(err)
			}
			claim, err := Claim(ctx, root, "T", "agent", time.Minute)
			if err != nil {
				t.Fatal(err)
			}
			evidence := []byte("schemaVersion: 1\ncontextHash: " + claim.ContextHash + "\ncodeRevision: rev\nchecks: []\ntests:\n  - command: go test\n    exitCode: 0\n    summary: ok\n")
			if _, err = UpdateTasks(ctx, root, []UpdateRequest{{ID: "T", Status: "review", Version: 2, Actor: "agent", Evidence: evidence}}); err != nil {
				t.Fatal(err)
			}
			// 使用真实 SQLite 更新租约时间，避免依赖测试调度或延时。
			s, err := repository.OpenSession(ctx, root, handlers())
			if err != nil {
				t.Fatal(err)
			}
			if _, err = s.DB.Exec(`UPDATE task_state SET lease_until='2000-01-01T00:00:00Z' WHERE task_id='T'`); err != nil {
				t.Fatal(err)
			}
			s.Close()
			result, err := UpdateTasks(ctx, root, []UpdateRequest{{ID: "T", Status: transition, Version: 3, Actor: "reviewer"}})
			if err != nil || result[0].Status != transition {
				t.Fatalf("过期 review 转换: %+v %v", result, err)
			}
			if transition == "running" {
				d, err := GetTask(ctx, root, "T")
				if err != nil || d.Owner.String != "reviewer" {
					t.Fatalf("返工负责人: %+v %v", d, err)
				}
				until, err := time.Parse(time.RFC3339Nano, d.LeaseUntil.String)
				if err != nil || !until.After(time.Now()) {
					t.Fatalf("返工租约: %v %v", until, err)
				}
			}
		})
	}
}
