package jiratask

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"

	"mpcm/internal/core"
)

// sprintID 要求 Jira 的数字 ID，避免将任意文本拼入 API 路径。
func sprintID(id string) (string, error) {
	n, err := strconv.ParseUint(id, 10, 64)
	if err != nil || n == 0 {
		return "", errors.New("Jira sprint ID must be a positive integer")
	}
	return strconv.FormatUint(n, 10), nil
}

var _ core.IterationTaskSyncProvider = Provider{}

// ListInIteration 分页读取 sprint 中当前账号可见的项目任务。
func (p Provider) ListInIteration(ctx context.Context, it core.ProviderIteration) ([]core.Task, error) {
	id, err := sprintID(it.ID)
	if err != nil {
		return nil, err
	}
	if p.Client == nil || p.Project == "" {
		return nil, errors.New("Jira client and project are required for sprint synchronization")
	}
	token := ""
	seen := map[string]bool{}
	ids := map[string]bool{}
	tasks := []core.Task{}
	for {
		q := url.Values{"maxResults": {"100"}, "fields": {"summary,description,updated,parent,status,issuetype"}, "jql": {"project = " + strconvQuote(p.Project)}}
		if token != "" {
			q.Set("nextPageToken", token)
		}
		var page struct {
			Issues []issue `json:"issues"`
			Next   string  `json:"nextPageToken"`
			IsLast bool    `json:"isLast"`
		}
		if err = p.Client.Call(ctx, "GET", "/rest/software/1.0/sprint/"+id+"/issue?"+q.Encode(), nil, &page); err != nil {
			return nil, err
		}
		if page.Issues == nil {
			return nil, errors.New("Jira sprint response missing issues")
		}
		for _, i := range page.Issues {
			// 只同步故事、任务和配置的子任务，避免将 Epic 等其他类型误当需求。
			if !i.Fields.IssueType.Subtask && i.Fields.IssueType.ID != p.IssueType && i.Fields.IssueType.Name != "Task" && i.Fields.IssueType.Name != "任务" && i.Fields.IssueType.Name != "Story" && i.Fields.IssueType.Name != "故事" {
				continue
			}
			if i.Fields.IssueType.Subtask && p.SubtaskType != "" && i.Fields.IssueType.ID != p.SubtaskType {
				continue
			}
			task, e := asTask(i)
			if e != nil {
				return nil, e
			}
			if ids[task.ID] {
				return nil, fmt.Errorf("duplicate Jira task %q in sprint", task.ID)
			}
			ids[task.ID] = true
			tasks = append(tasks, task)
		}
		if page.IsLast {
			break
		}
		if page.Next == "" || seen[page.Next] {
			return nil, errors.New("Jira sprint returned invalid pagination token")
		}
		seen[page.Next] = true
		token = page.Next
	}
	// Jira 的 sprint 列表可能省略子任务；子任务继承需求的 sprint，需逐项读取。
	for _, parent := range append([]core.Task(nil), tasks...) {
		if parent.Type != core.TaskRequirement {
			continue
		}
		var detail struct {
			Key    string `json:"key"`
			Fields struct {
				Subtasks []struct {
					Key string `json:"key"`
				} `json:"subtasks"`
			} `json:"fields"`
		}
		if err := p.Client.Call(ctx, "GET", "/rest/api/3/issue/"+url.PathEscape(parent.ID)+"?fields=subtasks", nil, &detail); err != nil {
			return nil, fmt.Errorf("read subtasks of %q: %w", parent.ID, err)
		}
		if detail.Key != parent.ID || detail.Fields.Subtasks == nil {
			return nil, fmt.Errorf("Jira returned incomplete subtasks for %q", parent.ID)
		}
		for _, child := range detail.Fields.Subtasks {
			if child.Key == "" {
				return nil, fmt.Errorf("Jira returned invalid subtask for %q", parent.ID)
			}
			if ids[child.Key] {
				continue
			}
			t, e := p.Get(ctx, child.Key)
			if e != nil {
				return nil, fmt.Errorf("read subtask %q: %w", child.Key, e)
			}
			if t.Type != core.TaskSubtask || t.ParentID != parent.ID {
				return nil, fmt.Errorf("Jira subtask %q has unexpected parent or type", child.Key)
			}
			ids[t.ID] = true
			tasks = append(tasks, t)
		}
	}
	return tasks, nil
}

func (p Provider) CreateInIteration(ctx context.Context, t core.Task, it core.ProviderIteration) (core.Task, error) {
	id, err := sprintID(it.ID)
	if err != nil {
		return core.Task{}, core.NotApplied(err)
	}
	// 子任务继承父任务的 sprint，不得将它单独移动到 sprint。
	if t.ParentID != "" {
		tasks, e := p.ListInIteration(ctx, core.ProviderIteration{ID: id})
		if e != nil {
			return core.Task{}, core.NotApplied(e)
		}
		found := false
		for _, task := range tasks {
			if task.ID == t.ParentID {
				found = true
				break
			}
		}
		if !found {
			return core.Task{}, core.NotApplied(fmt.Errorf("parent %q is not visible in Jira sprint %s", t.ParentID, id))
		}
	} else {
		var sprint struct {
			State string `json:"state"`
		}
		if e := p.Client.Call(ctx, "GET", "/rest/agile/1.0/sprint/"+id, nil, &sprint); e != nil {
			return core.Task{}, core.NotApplied(e)
		}
		if sprint.State != "active" && sprint.State != "future" {
			return core.Task{}, core.NotApplied(fmt.Errorf("Jira sprint %s is not active or future", id))
		}
	}
	task, err := p.Create(ctx, t)
	if err != nil {
		return core.Task{}, err
	}
	if task.ParentID != t.ParentID {
		return core.Task{}, fmt.Errorf("Jira task %q created with unexpected parent %q; reconcile before retrying", task.ID, task.ParentID)
	}
	if t.ParentID == "" {
		if err = p.Client.Call(ctx, "POST", "/rest/agile/1.0/sprint/"+id+"/issue", map[string]any{"issues": []string{task.ID}}, nil); err != nil {
			return core.Task{}, fmt.Errorf("Jira task %q created but moving to sprint %s failed or is uncertain; reconcile before retrying: %w", task.ID, id, err)
		}
	}
	return task, nil
}
