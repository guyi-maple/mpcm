package provider

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"mpcm/internal/domain"
	"mpcm/internal/output"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"mpcm/internal/application"
	"mpcm/internal/provider/ones"
	"mpcm/internal/workspace"
)

// TaskSummary 是所有 provider 对外一致的任务摘要；不可获得的字段以 null 表示。
type TaskSummary struct {
	ID        string `json:"id"`
	Iteration string `json:"iteration"`
	Title     string `json:"title"`
	Status    string `json:"status"`
	Version   *int   `json:"version"`
	Ready     *bool  `json:"ready"`
}
type TaskPage struct {
	Items      []TaskSummary `json:"items"`
	NextCursor *string       `json:"nextCursor"`
}
type TaskProvider interface {
	ListTasks(context.Context, string, string, int, string) (TaskPage, error)
	GetTask(context.Context, string) (TaskDetail, error)
	Claim(context.Context, string, ClaimOptions) (ClaimResult, error)
	CreateTask(context.Context, CreateTaskOptions) (CreatedTask, error)
	SetReferences(context.Context, []ReferenceUpdate) (ReferenceResult, error)
	Dependencies(context.Context, string) (DependencyResult, error)
	AddDependency(context.Context, string, string) (DependencyResult, error)
	ConfigureDependencyField(context.Context, string) (DependencyField, error)
	CreateBatch(context.Context, BatchCreateOptions) (BatchCreateResult, error)
	Context(context.Context, string, ContextOptions) (TaskContext, error)
	Renew(context.Context, string, RenewOptions) (ClaimResult, error)
	Transitions(context.Context, string) (TransitionsResult, error)
	Transition(context.Context, string, TransitionOptions) (ClaimResult, error)
	Next(context.Context, string, int) (NextResult, error)
	Assign(context.Context, string, string) (AssignmentResult, error)
	Recover(context.Context, string, string, string) (ClaimResult, error)
	BulkUpdate(context.Context, []application.UpdateRequest) (BulkResult, error)
}

// OpenTasks 根据最近连接的 provider 构造任务服务，调用方只依赖统一契约。
func OpenTasks(root string) (TaskProvider, error) { return Open(root) }

type fileTasks struct{ root string }

func (p fileTasks) ListTasks(ctx context.Context, iteration, status string, limit int, cursor string) (TaskPage, error) {
	state, err := workspace.Discover(p.root, p.root)
	if err != nil {
		return TaskPage{}, err
	}
	if iteration == "" {
		if _, e := os.Lstat(filepath.Join(p.root, ".mpcm-local", "current-iteration.json")); e == nil {
			project, _, e := application.ReadProject(ctx, state)
			if e != nil {
				return TaskPage{}, e
			}
			selected, e := workspace.GetCurrentIteration(p.root, "file", project.ID)
			if e != nil {
				return TaskPage{}, e
			}
			iteration = selected.ID
		} else if !os.IsNotExist(e) {
			return TaskPage{}, e
		}
	}
	raw, err := application.ListTasks(ctx, state, iteration, status, limit, cursor)
	if err != nil {
		return TaskPage{}, err
	}
	page := TaskPage{Items: []TaskSummary{}, NextCursor: raw.NextCursor}
	for _, item := range raw.Items {
		version, ready := item.Version, item.Ready
		page.Items = append(page.Items, TaskSummary{ID: item.ID, Iteration: item.Module, Title: item.Title, Status: item.Status, Version: &version, Ready: &ready})
	}
	return page, nil
}

type onesTasks struct{ root string }

func (p onesTasks) ListTasks(ctx context.Context, iteration, status string, limit int, cursor string) (TaskPage, error) {
	if iteration == "" {
		cfg, err := ones.Load(p.root)
		if err != nil {
			return TaskPage{}, err
		}
		selected, err := workspace.GetCurrentIteration(p.root, "ones.cn", cfg.ProjectID)
		if err != nil {
			return TaskPage{}, err
		}
		iteration = selected.ID
	}
	items, err := ones.SprintTasks(ctx, p.root, iteration)
	if err != nil {
		return TaskPage{}, err
	}
	selected := make([]ones.SprintTask, 0, len(items))
	for _, item := range items {
		item.StatusID = ones.NormalizedStatus(item.StatusName)
		selected = append(selected, item)
	}
	raw, err := ones.PaginateTasks(selected, iteration, status, cursor, limit)
	if err != nil {
		return TaskPage{}, err
	}
	page := TaskPage{Items: []TaskSummary{}, NextCursor: raw.NextCursor}
	for _, item := range raw.Items {
		page.Items = append(page.Items, TaskSummary{ID: item.ID, Iteration: iteration, Title: item.Title, Status: ones.NormalizedStatus(item.StatusName)})
	}
	return page, nil
}

// TaskDetail 和 ClaimResult 对所有 provider 使用相同字段；缺失能力以 null 表达。
type TaskDefinition struct {
	ID                 string             `json:"id"`
	Title              string             `json:"title"`
	Description        string             `json:"description"`
	Priority           *string            `json:"priority"`
	ParentID           string             `json:"parentId"`
	Assignee           string             `json:"assignee"`
	Dependencies       []string           `json:"dependencies"`
	DesignRefs         []domain.DesignRef `json:"designRefs"`
	Scope              []string           `json:"scope"`
	ForbiddenScope     []string           `json:"forbiddenScope"`
	AcceptanceCriteria []string           `json:"acceptanceCriteria"`
}

func taskDefinition(t domain.Task) TaskDefinition {
	parent := t.ParentID
	if parent == "" {
		parent = t.RemoteParentID
	}
	var priority *string
	if t.Priority != "" {
		priority = &t.Priority
	}
	return TaskDefinition{ID: t.ID, Title: t.Title, Description: t.Description, Priority: priority, ParentID: parent, Assignee: t.Assignee, Dependencies: t.Dependencies, DesignRefs: t.DesignRefs, Scope: t.Scope, ForbiddenScope: t.ForbiddenScope, AcceptanceCriteria: t.AcceptanceCriteria}
}

// localTaskDefinition 中空数组表示文件中明确没有对应内容。
func localTaskDefinition(t domain.Task) TaskDefinition {
	if t.Dependencies == nil {
		t.Dependencies = []string{}
	}
	if t.DesignRefs == nil {
		t.DesignRefs = []domain.DesignRef{}
	}
	if t.AcceptanceCriteria == nil {
		t.AcceptanceCriteria = []string{}
	}
	if t.Scope == nil {
		t.Scope = []string{}
	}
	if t.ForbiddenScope == nil {
		t.ForbiddenScope = []string{}
	}
	return taskDefinition(t)
}

type TaskDetail struct {
	Task      TaskDefinition    `json:"task"`
	Iteration *string           `json:"iteration"`
	Status    string            `json:"status"`
	Version   *int              `json:"version"`
	State     *domain.TaskState `json:"state"`
}
type ClaimOptions struct {
	Actor          string
	Duration       time.Duration
	LeaseSpecified bool
	Force          bool
}
type ClaimResult struct {
	ID          string  `json:"id"`
	Status      string  `json:"status"`
	Version     *int    `json:"version"`
	LeaseUntil  *string `json:"leaseUntil"`
	ContextHash *string `json:"contextHash"`
	SessionID   *string `json:"sessionId"`
	Forced      bool    `json:"forced"`
}

func (p fileTasks) GetTask(ctx context.Context, id string) (TaskDetail, error) {
	state, err := workspace.Discover(p.root, p.root)
	if err != nil {
		return TaskDetail{}, err
	}
	v, err := application.GetTask(ctx, state, id)
	if err != nil {
		return TaskDetail{}, err
	}
	iteration, version, taskState := v.Module, v.Version, v.State
	return TaskDetail{Task: localTaskDefinition(v.Task), Iteration: &iteration, Status: v.Status, Version: &version, State: &taskState}, nil
}
func (p onesTasks) GetTask(ctx context.Context, id string) (TaskDetail, error) {
	v, err := ones.GetIssueView(ctx, p.root, id)
	if err != nil {
		return TaskDetail{}, err
	}
	fields, err := ones.ReadTaskFields(ctx, p.root, v.Issue)
	if err != nil {
		return TaskDetail{}, err
	}
	task := domain.Task{ID: v.Issue.ID, Title: v.Issue.Title, Description: fields.Description, Assignee: v.Issue.Assignee.ID, ParentID: fields.ParentID}
	if fields.Priority != nil {
		task.Priority = *fields.Priority
	}
	var iteration *string
	if fields.IterationID != "" {
		iteration = &fields.IterationID
	}
	if state, e := workspace.Discover(p.root, p.root); e == nil {
		if local, e := application.GetTask(ctx, state, id); e == nil {
			task.DesignRefs = local.Task.DesignRefs
			task.Dependencies = local.Task.Dependencies
			task.AcceptanceCriteria = local.Task.AcceptanceCriteria
			task.Scope = local.Task.Scope
			task.ForbiddenScope = local.Task.ForbiddenScope
		}
	}
	cfg, err := ones.Load(p.root)
	if err != nil {
		return TaskDetail{}, err
	}
	if cfg.Fields.Dependencies != "" {
		deps, e := ones.ReadIssueDependencies(ctx, p.root, id)
		if e != nil {
			return TaskDetail{}, e
		}
		task.Dependencies = deps
	}
	return TaskDetail{Task: taskDefinition(task), Iteration: iteration, Status: ones.NormalizedStatus(v.Issue.Status.Name)}, nil
}
func (p fileTasks) Claim(ctx context.Context, id string, opts ClaimOptions) (ClaimResult, error) {
	if opts.Force {
		return ClaimResult{}, fmt.Errorf("requested claim options are unsupported")
	}
	state, err := workspace.Discover(p.root, p.root)
	if err != nil {
		return ClaimResult{}, err
	}
	v, err := application.Claim(ctx, state, id, opts.Actor, opts.Duration)
	if err != nil {
		return ClaimResult{}, err
	}
	version, lease, hash, session := v.Version, v.LeaseUntil, v.ContextHash, v.SessionID
	return ClaimResult{ID: v.ID, Status: v.Status, Version: &version, LeaseUntil: &lease, ContextHash: &hash, SessionID: &session}, nil
}
func (p onesTasks) Claim(ctx context.Context, id string, opts ClaimOptions) (ClaimResult, error) {
	if opts.LeaseSpecified {
		return ClaimResult{}, fmt.Errorf("selected provider does not support leases")
	}
	v, err := ones.ClaimByStatus(ctx, p.root, id, "", opts.Force)
	if err != nil {
		return ClaimResult{}, err
	}
	return ClaimResult{ID: v.ID, Status: ones.NormalizedStatus(v.Status), Forced: v.Forced}, nil
}

// CreateTaskOptions 只包含跨 provider 共有的任务创建字段。
type CreateTaskOptions struct {
	Iteration   string
	Title       string
	Description string
	ParentID    string
}
type CreatedTask struct {
	ID        string `json:"id"`
	Iteration string `json:"iteration"`
}

func (p fileTasks) CreateTask(ctx context.Context, opts CreateTaskOptions) (CreatedTask, error) {
	state, err := workspace.Discover(p.root, p.root)
	if err != nil {
		return CreatedTask{}, err
	}
	if opts.Iteration == "" {
		project, _, e := application.ReadProject(ctx, state)
		if e != nil {
			return CreatedTask{}, e
		}
		selected, e := workspace.GetCurrentIteration(p.root, "file", project.ID)
		if e != nil {
			return CreatedTask{}, e
		}
		opts.Iteration = selected.ID
	}
	b := make([]byte, 8)
	if _, err = rand.Read(b); err != nil {
		return CreatedTask{}, err
	}
	id := "T-" + hex.EncodeToString(b)
	task := domain.Task{ID: id, Title: opts.Title, Description: opts.Description, ParentID: opts.ParentID, DesignRefs: []domain.DesignRef{}, AcceptanceCriteria: []string{}}
	if err = application.CreateTask(ctx, state, opts.Iteration, task); err != nil {
		return CreatedTask{}, err
	}
	return CreatedTask{ID: id, Iteration: opts.Iteration}, nil
}
func (p onesTasks) CreateTask(ctx context.Context, opts CreateTaskOptions) (CreatedTask, error) {

	if strings.TrimSpace(opts.Description) == "" {
		return CreatedTask{}, fmt.Errorf("task description is required")
	}
	if opts.Iteration == "" {
		cfg, err := ones.Load(p.root)
		if err != nil {
			return CreatedTask{}, err
		}
		selected, err := workspace.GetCurrentIteration(p.root, "ones.cn", cfg.ProjectID)
		if err != nil {
			return CreatedTask{}, err
		}
		opts.Iteration = selected.ID
	}
	raw, err := ones.CreateIssue(ctx, p.root, opts.Iteration, opts.Title, opts.Description, opts.ParentID)
	if err != nil {
		return CreatedTask{}, err
	}
	var result struct {
		ID string `json:"id"`
	}
	if err = json.Unmarshal(raw, &result); err != nil || result.ID == "" {
		return CreatedTask{}, fmt.Errorf("creation result unknown; check tasks before retrying")
	}
	return CreatedTask{ID: result.ID, Iteration: opts.Iteration}, nil
}

type ReferenceUpdate struct {
	ID   string             `json:"id"`
	Refs []domain.DesignRef `json:"refs"`
}
type ReferenceResult struct {
	Updated int `json:"updated"`
}

func (p fileTasks) SetReferences(ctx context.Context, updates []ReferenceUpdate) (ReferenceResult, error) {
	state, err := workspace.Discover(p.root, p.root)
	if err != nil {
		return ReferenceResult{}, err
	}
	local := make([]application.TaskRefsUpdate, 0, len(updates))
	for _, u := range updates {
		local = append(local, application.TaskRefsUpdate{ID: u.ID, Refs: u.Refs})
	}
	if err = application.SetTaskRefsBatch(ctx, state, local); err != nil {
		return ReferenceResult{}, err
	}
	return ReferenceResult{Updated: len(updates)}, nil
}
func (p onesTasks) SetReferences(ctx context.Context, updates []ReferenceUpdate) (ReferenceResult, error) {
	state, err := workspace.Discover(p.root, p.root)
	if err != nil {
		return ReferenceResult{}, err
	}
	local := make([]application.TaskRefsUpdate, 0, len(updates))
	for _, u := range updates {
		local = append(local, application.TaskRefsUpdate{ID: u.ID, Refs: u.Refs})
	}
	if err = application.SetTaskRefsBatch(ctx, state, local); err != nil {
		return ReferenceResult{}, err
	}
	for _, u := range updates {
		if len(u.Refs) > 0 {
			if e := ones.AdvanceRequirement(ctx, p.root, u.ID); e != nil {
				return ReferenceResult{}, fmt.Errorf("local references saved but task %s transition failed: %w", u.ID, e)
			}
		}
	}
	return ReferenceResult{Updated: len(updates)}, nil
}

type DependencyResult struct {
	Task         string   `json:"task"`
	Dependencies []string `json:"dependencies"`
}

func (p fileTasks) Dependencies(ctx context.Context, id string) (DependencyResult, error) {
	state, err := workspace.Discover(p.root, p.root)
	if err != nil {
		return DependencyResult{}, err
	}
	task, err := application.GetTask(ctx, state, id)
	if err != nil {
		return DependencyResult{}, err
	}
	deps := task.Task.Dependencies
	if deps == nil {
		deps = []string{}
	}
	return DependencyResult{Task: id, Dependencies: deps}, nil
}
func (p onesTasks) Dependencies(ctx context.Context, id string) (DependencyResult, error) {
	deps, err := ones.ReadIssueDependencies(ctx, p.root, id)
	if err != nil {
		return DependencyResult{}, err
	}
	return DependencyResult{Task: id, Dependencies: deps}, nil
}
func (p fileTasks) AddDependency(ctx context.Context, id, dependency string) (DependencyResult, error) {
	state, err := workspace.Discover(p.root, p.root)
	if err != nil {
		return DependencyResult{}, err
	}
	deps, err := application.AddTaskDependency(ctx, state, id, dependency)
	if err != nil {
		return DependencyResult{}, err
	}
	return DependencyResult{Task: id, Dependencies: deps}, nil
}
func (p onesTasks) AddDependency(ctx context.Context, id, dependency string) (DependencyResult, error) {
	deps, err := ones.AddIssueDependency(ctx, p.root, id, dependency)
	if err != nil {
		return DependencyResult{}, err
	}
	return DependencyResult{Task: id, Dependencies: deps}, nil
}

type DependencyField struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func (p fileTasks) ConfigureDependencyField(ctx context.Context, id string) (DependencyField, error) {
	return DependencyField{}, fmt.Errorf("selected provider does not support dependency field configuration")
}
func (p onesTasks) ConfigureDependencyField(ctx context.Context, id string) (DependencyField, error) {
	name, err := ones.ConfigureDependencyField(ctx, p.root, id)
	if err != nil {
		return DependencyField{}, err
	}
	return DependencyField{ID: id, Name: name}, nil
}

type BatchCreateOptions struct {
	Iteration string
	Plan      []byte
	Receipt   string
}
type BatchCreateResult struct {
	Created  map[string]string `json:"created"`
	InFlight *string           `json:"inFlight"`
}

func (p onesTasks) CreateBatch(ctx context.Context, opts BatchCreateOptions) (BatchCreateResult, error) {
	if opts.Iteration == "" {
		cfg, err := ones.Load(p.root)
		if err != nil {
			return BatchCreateResult{}, err
		}
		selected, err := workspace.GetCurrentIteration(p.root, "ones.cn", cfg.ProjectID)
		if err != nil {
			return BatchCreateResult{}, err
		}
		opts.Iteration = selected.ID
	}
	receipt, err := ones.BatchCreateTasks(ctx, p.root, opts.Iteration, opts.Receipt, opts.Plan)
	if err != nil {
		return BatchCreateResult{}, err
	}
	result := BatchCreateResult{Created: receipt.Created}
	if receipt.InFlight != "" {
		result.InFlight = &receipt.InFlight
	}
	return result, nil
}
func (p fileTasks) CreateBatch(ctx context.Context, opts BatchCreateOptions) (BatchCreateResult, error) {
	state, err := workspace.Discover(p.root, p.root)
	if err != nil {
		return BatchCreateResult{}, err
	}
	if opts.Iteration == "" {
		project, _, e := application.ReadProject(ctx, state)
		if e != nil {
			return BatchCreateResult{}, e
		}
		selected, e := workspace.GetCurrentIteration(p.root, "file", project.ID)
		if e != nil {
			return BatchCreateResult{}, e
		}
		opts.Iteration = selected.ID
	}
	plan, err := domain.ParseTasks(opts.Plan)
	if err != nil {
		return BatchCreateResult{}, err
	}
	if plan.ModuleID != opts.Iteration {
		return BatchCreateResult{}, fmt.Errorf("iteration id mismatch")
	}
	hashes, err := application.ReadModuleHashes(ctx, state, opts.Iteration)
	if err != nil {
		return BatchCreateResult{}, err
	}
	design, err := application.ReadDesign(ctx, state, opts.Iteration, "", false, true)
	if err != nil {
		return BatchCreateResult{}, err
	}
	if err = application.ApplyIterationPlan(ctx, state, opts.Iteration, []byte(design.Content), opts.Plan, hashes.DesignHash, hashes.TasksHash); err != nil {
		return BatchCreateResult{}, err
	}
	created := map[string]string{}
	for _, task := range plan.Tasks {
		created[task.ID] = task.ID
	}
	return BatchCreateResult{Created: created}, nil
}

type ContextOptions struct {
	MaxTokens  int
	Known      map[string]string
	ReuseKnown bool
}
type TaskContext struct {
	TaskID       string                          `json:"taskId"`
	Project      map[string]any                  `json:"project"`
	Task         TaskDefinition                  `json:"task"`
	Sections     []application.ContextSection    `json:"sections"`
	Dependencies []application.ContextDependency `json:"dependencies"`
	Budget       map[string]any                  `json:"budget"`
	Omitted      []string                        `json:"omitted"`
	ContextHash  string                          `json:"contextHash"`
}

// fitContextBudget 对统一输出重新计算预算，包含完整 JSON 响应包装。
func fitContextBudget(value *TaskContext, max int) error {
	if max < 1 {
		return fmt.Errorf("invalid context budget")
	}
	estimated := 0
	for {
		value.Budget = map[string]any{"requested": max, "estimated": estimated, "method": "utf8-byte-proxy", "complete": true}
		var b bytes.Buffer
		if err := output.Write(&b, output.Response{OK: true, Data: value}); err != nil {
			return err
		}
		if b.Len() == estimated {
			break
		}
		estimated = b.Len()
	}
	if estimated > max {
		return &application.BudgetError{Required: estimated, Limit: max}
	}
	return nil
}
func (p fileTasks) Context(ctx context.Context, id string, opts ContextOptions) (TaskContext, error) {
	state, err := workspace.Discover(p.root, p.root)
	if err != nil {
		return TaskContext{}, err
	}
	raw, err := application.BuildContextIncremental(ctx, state, id, opts.MaxTokens, opts.Known)
	if err != nil {
		return TaskContext{}, err
	}
	value := TaskContext{TaskID: raw.TaskID, Project: raw.Project, Task: localTaskDefinition(raw.Task), Sections: raw.Sections, Dependencies: raw.Dependencies, Omitted: raw.Omitted, ContextHash: raw.ContextHash}
	if err = fitContextBudget(&value, opts.MaxTokens); err != nil {
		return TaskContext{}, err
	}
	return value, nil
}
func (p onesTasks) Context(ctx context.Context, id string, opts ContextOptions) (TaskContext, error) {
	if opts.ReuseKnown || opts.Known != nil {
		return TaskContext{}, fmt.Errorf("incremental context is not supported")
	}
	raw, err := ones.BuildIssueContext(ctx, p.root, id, opts.MaxTokens)
	if err != nil {
		return TaskContext{}, err
	}
	project, ok := raw.Project.(domain.Project)
	if !ok {
		return TaskContext{}, fmt.Errorf("invalid project context")
	}
	detail, err := p.GetTask(ctx, id)
	if err != nil {
		return TaskContext{}, err
	}
	if detail.Status != ones.NormalizedStatus(raw.Task.Issue.Status.Name) {
		return TaskContext{}, fmt.Errorf("task changed while assembling context")
	}
	plain, e := ones.PlainDescription(ctx, p.root, raw.Task.Issue)
	if e != nil {
		return TaskContext{}, e
	}
	depIDs := make([]string, 0, len(raw.Dependencies))
	for _, dep := range raw.Dependencies {
		depIDs = append(depIDs, dep.Issue.ID)
	}
	if detail.Task.Description != plain || !slices.Equal(detail.Task.Dependencies, depIDs) || len(detail.Task.DesignRefs) != len(raw.Task.DesignRefs) {
		return TaskContext{}, fmt.Errorf("task changed while assembling context")
	}
	for i, ref := range raw.Task.DesignRefs {
		if detail.Task.DesignRefs[i].Module != ref.Module || detail.Task.DesignRefs[i].Section != ref.Section {
			return TaskContext{}, fmt.Errorf("task references changed while assembling context")
		}
	}
	sections := []application.ContextSection{}
	for _, sec := range raw.Sections {
		sections = append(sections, application.ContextSection{Module: sec.Module, Section: sec.Section, Hash: sec.Hash, Content: sec.Content, TaskIDs: sec.TaskIDs})
	}
	deps := []application.ContextDependency{}
	for _, dep := range raw.Dependencies {
		deps = append(deps, application.ContextDependency{ID: dep.Issue.ID, Status: ones.NormalizedStatus(dep.Issue.Status.Name)})
	}
	value := TaskContext{TaskID: id, Project: map[string]any{"objective": project.Objective, "constraints": project.Constraints, "technology": project.Technology}, Task: detail.Task, Sections: sections, Dependencies: deps, Omitted: []string{}, ContextHash: raw.ContextHash}
	if err = fitContextBudget(&value, opts.MaxTokens); err != nil {
		return TaskContext{}, err
	}
	return value, nil
}

type RenewOptions struct {
	Actor     string
	SessionID string
	Version   int
	Duration  time.Duration
}

func (p fileTasks) Renew(ctx context.Context, id string, opts RenewOptions) (ClaimResult, error) {
	state, err := workspace.Discover(p.root, p.root)
	if err != nil {
		return ClaimResult{}, err
	}
	v, err := application.Renew(ctx, state, id, opts.Actor, opts.SessionID, opts.Version, opts.Duration)
	if err != nil {
		return ClaimResult{}, err
	}
	version, lease, hash, session := v.Version, v.LeaseUntil, v.ContextHash, v.SessionID
	return ClaimResult{ID: v.ID, Status: v.Status, Version: &version, LeaseUntil: &lease, ContextHash: &hash, SessionID: &session}, nil
}
func (p onesTasks) Renew(ctx context.Context, id string, opts RenewOptions) (ClaimResult, error) {
	return ClaimResult{}, fmt.Errorf("selected provider does not support task leases")
}

type TransitionsResult struct {
	Task     string   `json:"task"`
	Statuses []string `json:"statuses"`
}
type TransitionOptions struct {
	Status    string
	Actor     string
	SessionID string
	Version   int
	Reason    string
	Evidence  []byte
}

func (p fileTasks) Transitions(ctx context.Context, id string) (TransitionsResult, error) {
	detail, err := p.GetTask(ctx, id)
	if err != nil {
		return TransitionsResult{}, err
	}
	states := []string{}
	switch detail.Status {
	case "running":
		states = []string{"review", "blocked", "failed", "pending"}
	case "review":
		states = []string{"running", "completed"}
	case "blocked", "failed", "completed":
		states = []string{"pending"}
	}
	return TransitionsResult{Task: id, Statuses: states}, nil
}
func (p onesTasks) Transitions(ctx context.Context, id string) (TransitionsResult, error) {
	states, err := ones.AvailableStatuses(ctx, p.root, id)
	if err != nil {
		return TransitionsResult{}, err
	}
	return TransitionsResult{Task: id, Statuses: states}, nil
}
func (p fileTasks) Transition(ctx context.Context, id string, opts TransitionOptions) (ClaimResult, error) {
	state, err := workspace.Discover(p.root, p.root)
	if err != nil {
		return ClaimResult{}, err
	}
	changes, err := application.UpdateTasks(ctx, state, []application.UpdateRequest{{ID: id, Status: opts.Status, Version: opts.Version, Actor: opts.Actor, SessionID: opts.SessionID, Reason: opts.Reason, Evidence: opts.Evidence}})
	if err != nil {
		return ClaimResult{}, err
	}
	v := changes[0]
	version := v.Version
	return ClaimResult{ID: v.ID, Status: v.Status, Version: &version}, nil
}
func (p onesTasks) Transition(ctx context.Context, id string, opts TransitionOptions) (ClaimResult, error) {
	if opts.Status == "review" || opts.Status == "completed" {
		return ClaimResult{}, fmt.Errorf("selected provider cannot validate required task evidence")
	}
	if opts.Status == "running" {
		view, err := ones.GetIssueView(ctx, p.root, id)
		if err != nil {
			return ClaimResult{}, err
		}
		if ones.NormalizedStatus(view.Issue.Status.Name) != "review" {
			return ClaimResult{}, fmt.Errorf("use task claim to start work")
		}
	}
	if len(opts.Evidence) > 0 || opts.Reason != "" {
		return ClaimResult{}, fmt.Errorf("selected provider does not support evidence or reason in transitions")
	}
	view, err := ones.TransitionToStatus(ctx, p.root, id, opts.Status)
	if err != nil {
		return ClaimResult{}, err
	}
	return ClaimResult{ID: id, Status: ones.NormalizedStatus(view.Issue.Status.Name)}, nil
}

type NextResult struct {
	Items          []TaskSummary  `json:"items"`
	BlockedReasons map[string]int `json:"blockedReasons"`
}

func (p fileTasks) Next(ctx context.Context, iteration string, limit int) (NextResult, error) {
	state, err := workspace.Discover(p.root, p.root)
	if err != nil {
		return NextResult{}, err
	}
	if iteration == "" {
		project, _, e := application.ReadProject(ctx, state)
		if e != nil {
			return NextResult{}, e
		}
		if _, e = os.Lstat(filepath.Join(p.root, ".mpcm-local", "current-iteration.json")); e == nil {
			selected, e := workspace.GetCurrentIteration(p.root, "file", project.ID)
			if e != nil {
				return NextResult{}, e
			}
			iteration = selected.ID
		} else if !os.IsNotExist(e) {
			return NextResult{}, e
		}
	}
	raw, err := application.NextTasks(ctx, state, iteration, limit)
	if err != nil {
		return NextResult{}, err
	}
	result := NextResult{Items: []TaskSummary{}, BlockedReasons: raw.BlockedReasons}
	for _, item := range raw.Items {
		version, ready := item.Version, item.Ready
		result.Items = append(result.Items, TaskSummary{ID: item.ID, Iteration: item.Module, Title: item.Title, Status: item.Status, Version: &version, Ready: &ready})
	}
	return result, nil
}
func (p onesTasks) Next(ctx context.Context, iteration string, limit int) (NextResult, error) {
	return NextResult{}, fmt.Errorf("selected provider cannot determine task readiness")
}

type AssignmentResult struct {
	Task     string `json:"task"`
	Assignee string `json:"assignee"`
}

func (p fileTasks) Assign(ctx context.Context, id, assignee string) (AssignmentResult, error) {
	state, err := workspace.Discover(p.root, p.root)
	if err != nil {
		return AssignmentResult{}, err
	}
	if err = application.AssignTask(ctx, state, id, assignee); err != nil {
		return AssignmentResult{}, err
	}
	return AssignmentResult{Task: id, Assignee: assignee}, nil
}
func (p onesTasks) Assign(ctx context.Context, id, assignee string) (AssignmentResult, error) {
	return AssignmentResult{}, fmt.Errorf("selected provider does not support task assignment")
}
func (p fileTasks) Recover(ctx context.Context, id, actor, reason string) (ClaimResult, error) {
	state, err := workspace.Discover(p.root, p.root)
	if err != nil {
		return ClaimResult{}, err
	}
	v, err := application.RecoverTask(ctx, state, id, actor, reason)
	if err != nil {
		return ClaimResult{}, err
	}
	version := v.Version
	return ClaimResult{ID: v.ID, Status: v.Status, Version: &version}, nil
}
func (p onesTasks) Recover(ctx context.Context, id, actor, reason string) (ClaimResult, error) {
	return ClaimResult{}, fmt.Errorf("selected provider does not support task lease recovery")
}

type BulkResult struct {
	Items []ClaimResult `json:"items"`
}

func (p fileTasks) BulkUpdate(ctx context.Context, updates []application.UpdateRequest) (BulkResult, error) {
	state, err := workspace.Discover(p.root, p.root)
	if err != nil {
		return BulkResult{}, err
	}
	changes, err := application.UpdateTasks(ctx, state, updates)
	if err != nil {
		return BulkResult{}, err
	}
	result := BulkResult{Items: []ClaimResult{}}
	for _, v := range changes {
		version := v.Version
		result.Items = append(result.Items, ClaimResult{ID: v.ID, Status: v.Status, Version: &version})
	}
	return result, nil
}
func (p onesTasks) BulkUpdate(ctx context.Context, updates []application.UpdateRequest) (BulkResult, error) {
	return BulkResult{}, fmt.Errorf("selected provider does not support atomic bulk updates")
}
