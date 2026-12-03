package ones

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"
	"time"
)

// ClaimTask 将租约放入工作流请求的描述字段，服务端负责校验工作流。
func ClaimTask(ctx context.Context, root, id, actor, workflow string, duration time.Duration) (Lease, error) {
	if strings.TrimSpace(workflow) == "" {
		return Lease{}, fmt.Errorf("ONES 领取需要指定 --workflow；请先查询 task workflows")
	}
	contextData, err := BuildIssueContext(ctx, root, id, 1000000)
	if err != nil {
		return Lease{}, err
	}
	for _, dep := range contextData.Dependencies {
		if dep.Issue.Status.Name != "开发完成" {
			return Lease{}, fmt.Errorf("依赖工作项 %s 尚未处于开发完成状态", dep.Issue.ID)
		}
	}
	cfg, client, err := openClient(ctx, root)
	if err != nil {
		return Lease{}, err
	}
	if cfg.Fields.Description != "field002" {
		return Lease{}, fmt.Errorf("请先映射 ONES 文本描述字段")
	}
	view, err := fetchIssue(ctx, cfg, client, id)
	if err != nil {
		return Lease{}, err
	}
	if view.DescriptionHash != contextData.Task.DescriptionHash || view.Issue.Status.ID != contextData.Task.Issue.Status.ID {
		return Lease{}, fmt.Errorf("工作项在领取前已改变")
	}
	if view.Issue.Status.Name != "待处理" && view.Issue.Status.Name != "未进行" && view.Issue.Status.Name != "未开始" {
		return Lease{}, fmt.Errorf("工作项不处于可领取的待处理状态")
	}
	if view.Issue.Assignee.ID != "" {
		raw, err := client.CallTool(ctx, "who_am_i", map[string]any{})
		if err != nil {
			return Lease{}, err
		}
		var user struct {
			Data struct {
				ID string `json:"id"`
			} `json:"data"`
		}
		if err = structured(raw, &user); err != nil || user.Data.ID == "" {
			return Lease{}, fmt.Errorf("无法确认当前 ONES 用户身份")
		}
		if user.Data.ID != view.Issue.Assignee.ID {
			return Lease{}, fmt.Errorf("当前用户不是指定执行人")
		}
	}
	_, block, found, err := parseDescriptionBlock(view.Issue.Description)
	if err != nil {
		return Lease{}, err
	}
	if !found {
		return Lease{}, fmt.Errorf("工作项缺少章节引用区块")
	}
	lease, err := claimLease(block.Lease, actor, contextData.ContextHash, duration, time.Now())
	if err != nil {
		return Lease{}, err
	}
	description, err := PutDescriptionLease(view.Issue.Description, lease)
	if err != nil {
		return Lease{}, err
	}
	if view.Issue.RichDescription != "" && view.Issue.RichDescription != view.Issue.Description {
		return Lease{}, fmt.Errorf("工作项包含无法安全保留的富文本")
	}
	raw, err := client.CallTool(ctx, "get_issue_executable_workflows", map[string]any{"issueID": id})
	if err != nil {
		return Lease{}, err
	}
	var flows struct {
		Data []struct {
			ID    string `json:"id"`
			Start string `json:"start"`
			End   string `json:"end"`
		} `json:"data"`
	}
	if err = structured(raw, &flows); err != nil {
		return Lease{}, err
	}
	target := ""
	for _, flow := range flows.Data {
		if flow.ID == workflow && flow.Start == view.Issue.Status.ID {
			target = flow.End
			break
		}
	}
	if target == "" {
		return Lease{}, fmt.Errorf("指定工作流不可从当前状态执行")
	}
	statusRaw, err := client.CallTool(ctx, "get_issue_status", map[string]any{"projectID": cfg.ProjectID})
	if err != nil {
		return Lease{}, err
	}
	var statuses struct {
		Data []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"data"`
	}
	if err = structured(statusRaw, &statuses); err != nil {
		return Lease{}, fmt.Errorf("无法确认工作流目标状态: %w", err)
	}
	targetName := ""
	for _, status := range statuses.Data {
		if status.ID == target {
			targetName = status.Name
			break
		}
	}
	if targetName != "开发中" && targetName != "进行中" {
		return Lease{}, fmt.Errorf("领取工作流的目标必须是开发中或进行中")
	}
	response, err := client.CallTool(ctx, "execute_issue_workflow", map[string]any{"issueID": id, "id": workflow, "fieldValues": []any{map[string]any{"fieldID": cfg.Fields.Description, "value": description}}})
	if err != nil {
		return Lease{}, fmt.Errorf("领取结果未知，请先重新读取工作项，勿自动重试: %w", err)
	}
	var ack struct {
		Result string `json:"result"`
	}
	if err = structured(response, &ack); err != nil {
		return Lease{}, fmt.Errorf("领取结果未知，请先重新读取工作项: %w", err)
	}
	updated, err := fetchIssue(ctx, cfg, client, id)
	if err != nil {
		return Lease{}, fmt.Errorf("领取后无法验证: %w", err)
	}
	_, newBlock, ok, err := parseDescriptionBlock(updated.Issue.Description)
	if err != nil || !ok || newBlock.Lease == nil || *newBlock.Lease != *lease || updated.Issue.Status.ID != target {
		return Lease{}, fmt.Errorf("领取后状态或租约与预期不一致，请重新读取")
	}
	return *lease, nil
}

// TransitionTask 使用服务端当前可执行工作流；请求结果不确定时不自动重试。
func TransitionTask(ctx context.Context, root, id, workflow, actor, session string, version int) (IssueView, error) {
	if workflow == "" {
		return IssueView{}, fmt.Errorf("workflow ID is required")
	}
	cfg, client, err := openClient(ctx, root)
	if err != nil {
		return IssueView{}, err
	}
	view, err := fetchIssue(ctx, cfg, client, id)
	if err != nil {
		return IssueView{}, err
	}
	_, block, found, err := parseDescriptionBlock(view.Issue.Description)
	if err != nil {
		return IssueView{}, err
	}
	if !found || block.Lease == nil {
		return IssueView{}, fmt.Errorf("工作项没有租约")
	}
	l := block.Lease
	expires, err := time.Parse(time.RFC3339Nano, l.ExpiresAt)
	if err != nil || !expires.After(time.Now()) || l.Owner != actor || l.SessionID != session || l.Version != version {
		return IssueView{}, fmt.Errorf("租约持有人、会话、版本或有效期不匹配")
	}
	raw, err := client.CallTool(ctx, "get_issue_executable_workflows", map[string]any{"issueID": id})
	if err != nil {
		return IssueView{}, err
	}
	var result struct {
		Data []struct {
			ID    string `json:"id"`
			Start string `json:"start"`
			End   string `json:"end"`
		} `json:"data"`
	}
	if err = structured(raw, &result); err != nil {
		return IssueView{}, err
	}
	target := ""
	for _, flow := range result.Data {
		if flow.ID == workflow && flow.Start == view.Issue.Status.ID {
			target = flow.End
			break
		}
	}
	if target == "" {
		return IssueView{}, fmt.Errorf("指定工作流不可从当前状态执行")
	}
	if cfg.Fields.Description != "field002" {
		return IssueView{}, fmt.Errorf("请先映射 ONES 文本描述字段")
	}
	if view.Issue.RichDescription != "" && view.Issue.RichDescription != view.Issue.Description {
		return IssueView{}, fmt.Errorf("工作项包含无法安全保留的富文本")
	}
	statusRaw, err := client.CallTool(ctx, "get_issue_status", map[string]any{"projectID": cfg.ProjectID})
	if err != nil {
		return IssueView{}, err
	}
	var statusList struct {
		Data []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"data"`
	}
	if err = structured(statusRaw, &statusList); err != nil {
		return IssueView{}, err
	}
	statusName := ""
	for _, s := range statusList.Data {
		if s.ID == target {
			statusName = s.Name
			break
		}
	}
	if statusName == "" {
		return IssueView{}, fmt.Errorf("无法确认目标状态")
	}
	current, err := BuildIssueContext(ctx, root, id, 1000000)
	if err != nil {
		return IssueView{}, fmt.Errorf("无法校验任务上下文: %w", err)
	}
	if l.ContextHash == "" || l.ContextHash != current.ContextHash {
		return IssueView{}, fmt.Errorf("任务上下文与领取时不一致")
	}
	if statusName == "开发完成" {
		for _, dep := range current.Dependencies {
			if dep.Issue.Status.Name != "开发完成" {
				return IssueView{}, fmt.Errorf("依赖工作项 %s 尚未处于开发完成状态", dep.Issue.ID)
			}
		}
	}
	nextLease := *l
	nextLease.Version++
	if statusName == "开发完成" {
		nextLease.ExpiresAt = time.Now().UTC().Format(time.RFC3339Nano)
	}
	nextDescription, err := PutDescriptionLease(view.Issue.Description, &nextLease)
	if err != nil {
		return IssueView{}, err
	}
	response, err := client.CallTool(ctx, "execute_issue_workflow", map[string]any{"issueID": id, "id": workflow, "fieldValues": []any{map[string]any{"fieldID": cfg.Fields.Description, "value": nextDescription}}})
	if err != nil {
		return IssueView{}, fmt.Errorf("流转结果未知，请先重新读取工作项，勿自动重试: %w", err)
	}
	var ack struct {
		Result string `json:"result"`
	}
	if err = structured(response, &ack); err != nil {
		return IssueView{}, fmt.Errorf("流转结果未知，请先重新读取工作项，勿自动重试: %w", err)
	}
	updated, err := fetchIssue(ctx, cfg, client, id)
	if err != nil {
		return IssueView{}, fmt.Errorf("流转后无法验证状态: %w", err)
	}
	if updated.Issue.Status.ID != target {
		return IssueView{}, fmt.Errorf("流转后状态与预期不一致，请重新读取")
	}
	// 完成时将租约置为过期，并保留版本用于后续识别。
	_, leaseBlock, ok, err := parseDescriptionBlock(updated.Issue.Description)
	if err != nil || !ok || leaseBlock.Lease == nil || *leaseBlock.Lease != nextLease {
		return IssueView{}, fmt.Errorf("流转后租约发生变化，请重新读取")
	}
	return updated, nil
}

// RenewTaskLease 仅续租，要求已存在有效的远端租约及匹配的版本和会话。
func RenewTaskLease(ctx context.Context, root, id, actor, session string, version int, duration time.Duration) (Lease, error) {
	cfg, client, err := openClient(ctx, root)
	if err != nil {
		return Lease{}, err
	}
	view, err := fetchIssue(ctx, cfg, client, id)
	if err != nil {
		return Lease{}, err
	}
	_, block, found, err := parseDescriptionBlock(view.Issue.Description)
	if err != nil {
		return Lease{}, err
	}
	if !found {
		return Lease{}, fmt.Errorf("工作项缺少租约区块")
	}
	lease, err := renewLease(block.Lease, actor, session, version, duration, time.Now())
	if err != nil {
		return Lease{}, err
	}
	updated, err := PutDescriptionLease(view.Issue.Description, lease)
	if err != nil {
		return Lease{}, err
	}
	if _, err = writeDescription(ctx, cfg, client, view, updated); err != nil {
		return Lease{}, err
	}
	return *lease, nil
}

// claimLease 负责租约本身的校验；并发写入不是原子操作。
func claimLease(current *Lease, actor, contextHash string, duration time.Duration, now time.Time) (*Lease, error) {
	if strings.TrimSpace(actor) == "" || contextHash == "" || duration <= 0 || duration > 24*time.Hour {
		return nil, fmt.Errorf("invalid lease request")
	}
	version := 1
	if current != nil {
		expiry, err := time.Parse(time.RFC3339Nano, current.ExpiresAt)
		if err != nil {
			return nil, fmt.Errorf("invalid lease expiration")
		}
		if expiry.After(now) {
			return nil, fmt.Errorf("task already has an active lease")
		}
		version = current.Version + 1
	}
	var token [16]byte
	if _, err := rand.Read(token[:]); err != nil {
		return nil, err
	}
	return &Lease{Version: version, Owner: actor, SessionID: hex.EncodeToString(token[:]), ExpiresAt: now.UTC().Add(duration).Format(time.RFC3339Nano), ContextHash: contextHash}, nil
}
func renewLease(current *Lease, actor, session string, version int, duration time.Duration, now time.Time) (*Lease, error) {
	if current == nil || actor == "" || session == "" || duration <= 0 || duration > 24*time.Hour {
		return nil, fmt.Errorf("invalid lease request")
	}
	if current.Version != version {
		return nil, fmt.Errorf("lease version changed")
	}
	expiry, err := time.Parse(time.RFC3339Nano, current.ExpiresAt)
	if err != nil || !expiry.After(now) || current.Owner != actor || current.SessionID != session {
		return nil, fmt.Errorf("lease ownership or expiration conflict")
	}
	updated := *current
	updated.Version++
	updated.ExpiresAt = now.UTC().Add(duration).Format(time.RFC3339Nano)
	return &updated, nil
}
