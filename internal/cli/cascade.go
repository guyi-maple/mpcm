package cli

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"mpcm/internal/core"
)

// cascadeRecovery 在自动租约结果不确定时返回凭证，供操作者查询和恢复。
type cascadeRecovery struct {
	TaskID     string `json:"task_id"`
	Owner      string `json:"owner"`
	Credential string `json:"credential"`
	Fence      uint64 `json:"fence,omitempty"`
}
type cascadeResult struct {
	Completed []core.Task      `json:"auto_completed,omitempty"`
	Recovery  *cascadeRecovery `json:"recovery,omitempty"`
}

// cascadeParents 必须在迭代协调锁内调用；每一级都在领取后重新读取完整同级任务。
func cascadeParents(ctx context.Context, svc core.Service, store core.IterationTaskStore, iteration string, child core.Task, actor, parentWorkflow string) (cascadeResult, error) {
	result := cascadeResult{}
	if svc.Tasks == nil || svc.Coordination == nil || store == nil || iteration == "" || svc.TaskNamespace == "" {
		return result, core.NotApplied(core.ErrNotConfigured)
	}
	if child.Status != core.StatusDone {
		return result, core.NotApplied(fmt.Errorf("task %q is not complete", child.ID))
	}
	ids, err := store.ListIterationTasks(ctx, iteration, svc.TaskNamespace)
	if err != nil {
		return result, core.NotApplied(err)
	}
	members := map[string]bool{}
	for _, id := range ids {
		members[id] = true
	}
	if !members[child.ID] {
		return result, core.NotApplied(fmt.Errorf("task %q is not in iteration %q", child.ID, iteration))
	}
	if child.ParentID == "" {
		return result, nil
	}
	provider, ok := svc.Tasks.(core.TaskChildrenProvider)
	if !ok {
		return result, core.NotApplied(errors.New("task provider cannot enumerate complete direct children; automatic parent completion is unavailable"))
	}
	visited := map[string]bool{child.ID: true}
	for child.ParentID != "" {
		parentID := child.ParentID
		if visited[parentID] {
			return result, core.NotApplied(fmt.Errorf("task hierarchy cycle at %q", parentID))
		}
		visited[parentID] = true
		// 只有确认是外部需求才能停止；未同步的任务不能静默遗漏。
		if !members[parentID] {
			if external, ok := svc.Tasks.(core.ExternalParentProvider); ok {
				isExternal, err := external.IsExternalParent(ctx, parentID)
				if err != nil {
					return result, core.NotApplied(err)
				}
				if isExternal {
					return result, nil
				}
			}
			return result, core.NotApplied(fmt.Errorf("parent task %q is not associated with iteration %q; synchronize or associate it before retrying", parentID, iteration))
		}
		checkChildren := func() (bool, error) {
			children, e := provider.ListDirectChildren(ctx, parentID)
			if e != nil {
				return false, e
			}
			found := false
			seen := map[string]bool{}
			for _, v := range children {
				if v.ID == "" || v.ParentID != parentID || seen[v.ID] {
					return false, fmt.Errorf("invalid direct child of %q", parentID)
				}
				seen[v.ID] = true
				if v.ID == child.ID {
					found = true
				}
				if v.Status != core.StatusDone {
					return false, nil
				}
			}
			if !found {
				return false, fmt.Errorf("completed task %q missing from children of %q", child.ID, parentID)
			}
			return true, nil
		}
		ready, e := checkChildren()
		if e != nil {
			return result, core.NotApplied(e)
		}
		if !ready {
			return result, nil
		}
		parent, e := svc.Get(ctx, parentID)
		if e != nil {
			return result, core.NotApplied(e)
		}
		if parent.Status == core.StatusDone {
			child = parent
			continue
		}
		if !core.ValidTaskStatus(parent.Status) {
			return result, core.NotApplied(fmt.Errorf("parent %q has invalid status %q", parentID, parent.Status))
		}
		if status, ok := svc.Tasks.(core.RequirementStatusProvider); ok {
			if _, e = status.CheckClaimRequirement(ctx, parentID); e != nil {
				return result, core.NotApplied(e)
			}
		}
		var random [32]byte
		if _, e = rand.Read(random[:]); e != nil {
			return result, core.NotApplied(e)
		}
		secret := hex.EncodeToString(random[:])
		owner := "mpcm:auto:" + actor
		rec, e := svc.Coordination.Acquire(ctx, parentID, owner, secret, core.IterationLockTTL)
		if e != nil {
			if errors.Is(e, core.ErrLeaseConflict) {
				return result, core.NotApplied(fmt.Errorf("parent %q is already leased; retry task cascade after release: %w", parentID, e))
			}
			result.Recovery = &cascadeRecovery{TaskID: parentID, Owner: owner, Credential: secret}
			return result, fmt.Errorf("parent %q lease acquisition result unknown; inspect lease before retrying: %w", parentID, e)
		}
		release := func() error {
			releaseCtx := context.WithoutCancel(ctx)
			_, e := svc.Coordination.Release(releaseCtx, parentID, owner, secret, rec.Generation)
			if errors.Is(e, core.ErrLeaseConflict) {
				if _, renewErr := svc.Coordination.Renew(releaseCtx, parentID, owner, secret, rec.Generation, core.IterationLockTTL); renewErr == nil {
					_, e = svc.Coordination.Release(releaseCtx, parentID, owner, secret, rec.Generation)
				}
			}
			return e
		}
		fail := func(cause error, uncertain bool) (cascadeResult, error) {
			if !uncertain {
				if e := release(); e == nil {
					return result, core.NotApplied(cause)
				} else {
					cause = errors.Join(cause, fmt.Errorf("release parent lease: %w", e))
				}
			}
			result.Recovery = &cascadeRecovery{TaskID: parentID, Owner: owner, Credential: secret, Fence: rec.Generation}
			return result, fmt.Errorf("parent %q requires lease reconciliation: %w", parentID, cause)
		}
		ready, e = checkChildren()
		if e != nil {
			return fail(e, false)
		}
		if !ready {
			if e = release(); e != nil {
				result.Recovery = &cascadeRecovery{TaskID: parentID, Owner: owner, Credential: secret, Fence: rec.Generation}
				return result, fmt.Errorf("parent %q lease release failed: %w", parentID, e)
			}
			return result, nil
		}
		if status, ok := svc.Tasks.(core.RequirementStatusProvider); ok {
			if e = status.AfterClaimRequirement(ctx, parentID); e != nil {
				return fail(fmt.Errorf("parent claim succeeded but requirement update failed: %w", e), true)
			}
		}
		parent, e = svc.Get(ctx, parentID)
		if e != nil {
			return fail(e, false)
		}
		for parent.Status != core.StatusDone {
			next := core.StatusDone
			if parent.Status == core.StatusTodo {
				next = core.StatusDoing
			} else if parent.Status != core.StatusDoing {
				return fail(fmt.Errorf("parent %q has invalid status %q", parentID, parent.Status), false)
			}
			if _, e = svc.Coordination.Renew(ctx, parentID, owner, secret, rec.Generation, core.IterationLockTTL); e != nil {
				return fail(fmt.Errorf("renew parent lease: %w", e), true)
			}
			workflow := ""
			if next == core.StatusDone {
				workflow = parentWorkflow
			}
			parent, e = svc.Transition(ctx, core.Transition{TaskID: parentID, ExpectedVersion: parent.Version, Actor: actor, From: parent.Status, To: next, WorkflowID: workflow}, secret, rec.Generation)
			if e != nil {
				return fail(fmt.Errorf("automatic transition of parent %q failed: %w", parentID, e), !errors.Is(e, core.ErrOperationNotApplied))
			}
		}
		if e = release(); e != nil {
			result.Recovery = &cascadeRecovery{TaskID: parentID, Owner: owner, Credential: secret, Fence: rec.Generation}
			result.Completed = append(result.Completed, parent)
			return result, fmt.Errorf("parent %q completed but lease release failed: %w", parentID, e)
		}
		result.Completed = append(result.Completed, parent)
		child = parent
	}
	return result, nil
}
