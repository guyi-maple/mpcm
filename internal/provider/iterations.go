package provider

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"mpcm/internal/domain"
	"os"
	"regexp"

	"mpcm/internal/application"
	"mpcm/internal/provider/ones"
	"mpcm/internal/workspace"
)

type Iteration struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Dependencies []string `json:"dependencies"`
}
type IterationPage struct {
	Items    []Iteration `json:"items"`
	Complete *bool       `json:"complete"`
}
type IterationProvider interface {
	ListIterations(context.Context) (IterationPage, error)
	CreateIteration(context.Context, CreateIterationOptions) (CreatedIteration, error)
	SyncIteration(context.Context, string) (SyncResult, error)
	CurrentIteration(context.Context) (SelectedIteration, error)
	UseIteration(context.Context, string) (SelectedIteration, error)
	ApplyPlan(context.Context, string, PlanOptions) error
	BindIteration(context.Context, string, string) (BindResult, error)
	ReadDesign(context.Context, string, string, bool, bool) (application.DesignResult, error)
	ImportIteration(context.Context, string, []byte, []byte) (SelectedIteration, error)
	Hashes(context.Context, string) (application.ModuleHashes, error)
	ReplaceDesign(context.Context, string, PlanOptions) error
}

func OpenIterations(root string) (IterationProvider, error) { return Open(root) }

type fileIterations struct{ root string }

func (p fileIterations) ListIterations(ctx context.Context) (IterationPage, error) {
	root, err := workspace.Discover(p.root, p.root)
	if err != nil {
		return IterationPage{}, err
	}
	project, _, err := application.ReadProject(ctx, root)
	if err != nil {
		return IterationPage{}, err
	}
	complete := true
	page := IterationPage{Items: []Iteration{}, Complete: &complete}
	for _, item := range project.Modules {
		deps := item.Dependencies
		if deps == nil {
			deps = []string{}
		}
		page.Items = append(page.Items, Iteration{ID: item.ID, Name: item.Name, Dependencies: deps})
	}
	return page, nil
}

type onesIterations struct{ root string }

func (p onesIterations) ListIterations(ctx context.Context) (IterationPage, error) {
	raw, err := ones.ListSprints(ctx, p.root)
	if err != nil {
		return IterationPage{}, err
	}
	var sprints []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	if err = json.Unmarshal(raw, &sprints); err != nil {
		return IterationPage{}, err
	}
	page := IterationPage{Items: []Iteration{}}
	if len(sprints) < 50 {
		complete := true
		page.Complete = &complete
	}
	for _, item := range sprints {
		if item.ID == "" || item.Name == "" {
			return IterationPage{}, fmt.Errorf("invalid iteration response")
		}
		page.Items = append(page.Items, Iteration{ID: item.ID, Name: item.Name, Dependencies: nil})
	}
	return page, nil
}

type CreateIterationOptions struct {
	ID    string
	Name  string
	Start string
	End   string
}
type CreatedIteration struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

func (p fileIterations) CreateIteration(ctx context.Context, opts CreateIterationOptions) (CreatedIteration, error) {
	if opts.ID == "" {
		b := make([]byte, 8)
		if _, err := rand.Read(b); err != nil {
			return CreatedIteration{}, err
		}
		opts.ID = "iteration-" + hex.EncodeToString(b)
	}
	state, err := workspace.Discover(p.root, p.root)
	if err != nil {
		return CreatedIteration{}, err
	}
	if err = application.CreateIteration(ctx, state, opts.ID, opts.Name); err != nil {
		return CreatedIteration{}, err
	}
	project, _, err := application.ReadProject(ctx, state)
	if err != nil {
		return CreatedIteration{}, fmt.Errorf("iteration created but selection failed: %w", err)
	}
	if err = workspace.SetCurrentIteration(p.root, workspace.CurrentIteration{Provider: "file", ProjectID: project.ID, ID: opts.ID}); err != nil {
		return CreatedIteration{}, fmt.Errorf("iteration created but selection failed: %w", err)
	}
	return CreatedIteration{ID: opts.ID, Name: opts.Name}, nil
}
func (p onesIterations) CreateIteration(ctx context.Context, opts CreateIterationOptions) (CreatedIteration, error) {
	if opts.ID != "" {
		return CreatedIteration{}, fmt.Errorf("selected provider does not support an explicit iteration ID; omit the ID to generate one")
	}
	if opts.Start == "" {
		return CreatedIteration{}, fmt.Errorf("start date is required")
	}
	cfg, err := ones.Load(p.root)
	if err != nil {
		return CreatedIteration{}, err
	}
	raw, err := ones.CreateSprint(ctx, p.root, opts.Name, opts.Start, opts.End)
	if err != nil {
		return CreatedIteration{}, err
	}
	var result struct {
		ID string `json:"id"`
	}
	if json.Unmarshal(raw, &result) != nil || result.ID == "" {
		return CreatedIteration{}, fmt.Errorf("iteration created but ID missing; query before retrying")
	}
	if err = workspace.SetCurrentIteration(p.root, workspace.CurrentIteration{Provider: "ones.cn", ProjectID: cfg.ProjectID, ID: result.ID}); err != nil {
		return CreatedIteration{}, fmt.Errorf("iteration %s created but selection failed: %w", result.ID, err)
	}
	return CreatedIteration{ID: result.ID, Name: opts.Name}, nil
}

type SyncResult struct {
	Iteration string `json:"iteration"`
	Imported  int    `json:"imported"`
}

func (p fileIterations) SyncIteration(ctx context.Context, id string) (SyncResult, error) {
	return SyncResult{}, fmt.Errorf("selected provider does not support remote synchronization")
}

// SyncIteration 保持本地状态与章节引用，由 provider 处理远端格式及工作流。
func (p onesIterations) SyncIteration(ctx context.Context, id string) (SyncResult, error) {
	state, err := workspace.Discover(p.root, p.root)
	if err != nil {
		return SyncResult{}, err
	}
	binding, err := application.ReadIterationBinding(ctx, state, id)
	if err != nil {
		return SyncResult{}, err
	}
	cfg, err := ones.Load(p.root)
	if err != nil {
		return SyncResult{}, err
	}
	if cfg.ProjectID != binding.ProjectID {
		return SyncResult{}, fmt.Errorf("iteration belongs to a different project")
	}
	tasks, err := ones.SprintTasks(ctx, p.root, binding.IterationID)
	if err != nil {
		return SyncResult{}, err
	}
	if err = application.ImportRemoteTasks(ctx, state, id, tasks); err != nil {
		return SyncResult{}, err
	}
	for _, item := range tasks {
		local, e := application.GetTask(ctx, state, item.ID)
		if e != nil {
			return SyncResult{}, fmt.Errorf("tasks synchronized but references could not be read: %w", e)
		}
		if len(local.Task.DesignRefs) > 0 {
			if e = ones.AdvanceRequirement(ctx, p.root, item.ID); e != nil {
				return SyncResult{}, fmt.Errorf("tasks synchronized but task %s transition failed: %w", item.ID, e)
			}
		}
	}
	if err = workspace.SetCurrentIteration(p.root, workspace.CurrentIteration{Provider: "ones.cn", ProjectID: binding.ProjectID, ID: binding.IterationID}); err != nil {
		return SyncResult{}, fmt.Errorf("tasks synchronized but selection failed: %w", err)
	}
	return SyncResult{Iteration: id, Imported: len(tasks)}, nil
}

type SelectedIteration struct {
	ID string `json:"id"`
}

func (p fileIterations) CurrentIteration(ctx context.Context) (SelectedIteration, error) {
	project, err := ProjectIdentity(ctx, p.root)
	if err != nil {
		return SelectedIteration{}, err
	}
	v, err := workspace.GetCurrentIteration(p.root, "file", project)
	if err != nil {
		return SelectedIteration{}, err
	}
	return SelectedIteration{ID: v.ID}, nil
}
func (p onesIterations) CurrentIteration(ctx context.Context) (SelectedIteration, error) {
	project, err := ProjectIdentity(ctx, p.root)
	if err != nil {
		return SelectedIteration{}, err
	}
	v, err := workspace.GetCurrentIteration(p.root, "ones.cn", project)
	if err != nil {
		return SelectedIteration{}, err
	}
	return SelectedIteration{ID: v.ID}, nil
}
func (p fileIterations) UseIteration(ctx context.Context, id string) (SelectedIteration, error) {
	state, err := workspace.Discover(p.root, p.root)
	if err != nil {
		return SelectedIteration{}, err
	}
	project, _, err := application.ReadProject(ctx, state)
	if err != nil {
		return SelectedIteration{}, err
	}
	found := false
	for _, item := range project.Modules {
		if item.ID == id {
			found = true
			break
		}
	}
	if !found {
		return SelectedIteration{}, fmt.Errorf("iteration not found: %s", id)
	}
	if err = workspace.SetCurrentIteration(p.root, workspace.CurrentIteration{Provider: "file", ProjectID: project.ID, ID: id}); err != nil {
		return SelectedIteration{}, err
	}
	return SelectedIteration{ID: id}, nil
}
func (p onesIterations) UseIteration(ctx context.Context, id string) (SelectedIteration, error) {
	project, err := ones.SprintDetails(ctx, p.root, id)
	if err != nil {
		return SelectedIteration{}, err
	}
	if err = workspace.SetCurrentIteration(p.root, workspace.CurrentIteration{Provider: "ones.cn", ProjectID: project, ID: id}); err != nil {
		return SelectedIteration{}, err
	}
	return SelectedIteration{ID: id}, nil
}

type PlanOptions struct {
	Design             []byte
	Tasks              []byte
	ExpectedDesignHash string
	ExpectedTasksHash  string
}

func (p fileIterations) ApplyPlan(ctx context.Context, id string, opts PlanOptions) error {
	state, err := workspace.Discover(p.root, p.root)
	if err != nil {
		return err
	}
	return application.ApplyIterationPlan(ctx, state, id, opts.Design, opts.Tasks, opts.ExpectedDesignHash, opts.ExpectedTasksHash)
}
func (p onesIterations) ApplyPlan(ctx context.Context, id string, opts PlanOptions) error {
	state, err := workspace.Discover(p.root, p.root)
	if err != nil {
		return err
	}
	if err = application.ApplyIterationPlan(ctx, state, id, opts.Design, opts.Tasks, opts.ExpectedDesignHash, opts.ExpectedTasksHash); err != nil {
		return err
	}
	return p.afterPlan(ctx, state, id, opts.Tasks)
}
func (p onesIterations) afterPlan(ctx context.Context, state, id string, tasks []byte) error {
	binding, err := application.ReadIterationBinding(ctx, state, id)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("plan saved but binding failed: %w", err)
	}
	cfg, err := ones.Load(p.root)
	if err != nil {
		return err
	}
	if cfg.ProjectID != binding.ProjectID {
		return fmt.Errorf("plan saved but project does not match binding")
	}
	remote, err := ones.SprintTasks(ctx, p.root, binding.IterationID)
	if err != nil {
		return fmt.Errorf("plan saved but task query failed: %w", err)
	}
	ids := map[string]bool{}
	for _, t := range remote {
		ids[t.ID] = true
	}
	plan, err := domain.ParseTasks(tasks)
	if err != nil {
		return err
	}
	for _, task := range plan.Tasks {
		if ids[task.ID] && len(task.DesignRefs) > 0 {
			if err = ones.AdvanceRequirement(ctx, p.root, task.ID); err != nil {
				return fmt.Errorf("plan saved but task %s transition failed: %w", task.ID, err)
			}
		}
	}
	return nil
}

type BindResult struct {
	Iteration string `json:"iteration"`
	LinkedID  string `json:"linkedId"`
}

func (p fileIterations) BindIteration(ctx context.Context, id, linked string) (BindResult, error) {
	return BindResult{}, fmt.Errorf("selected provider does not support iteration binding")
}
func (p onesIterations) BindIteration(ctx context.Context, id, linked string) (BindResult, error) {
	project, err := ones.SprintDetails(ctx, p.root, linked)
	if err != nil {
		return BindResult{}, err
	}
	state, err := workspace.Discover(p.root, p.root)
	if err != nil {
		return BindResult{}, err
	}
	if err = application.BindIteration(ctx, state, id, project, linked); err != nil {
		return BindResult{}, err
	}
	return BindResult{Iteration: id, LinkedID: linked}, nil
}

var iterationPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)

func (p fileIterations) ReadDesign(ctx context.Context, id, section string, list, full bool) (application.DesignResult, error) {
	if !iterationPattern.MatchString(id) {
		return application.DesignResult{}, fmt.Errorf("invalid iteration ID")
	}
	state, err := workspace.Discover(p.root, p.root)
	if err != nil {
		return application.DesignResult{}, err
	}
	return application.ReadDesign(ctx, state, id, section, list, full)
}
func (p onesIterations) ReadDesign(ctx context.Context, id, section string, list, full bool) (application.DesignResult, error) {
	if !iterationPattern.MatchString(id) {
		return application.DesignResult{}, fmt.Errorf("invalid iteration ID")
	}
	state, err := workspace.Discover(p.root, p.root)
	if err != nil {
		state = p.root
	}
	return application.ReadDesign(ctx, state, id, section, list, full)
}

func (p fileIterations) ImportIteration(ctx context.Context, id string, design, tasks []byte) (SelectedIteration, error) {
	state, err := workspace.Discover(p.root, p.root)
	if err != nil {
		return SelectedIteration{}, err
	}
	if err = application.ImportModule(ctx, state, id, design, tasks); err != nil {
		return SelectedIteration{}, err
	}
	selected, err := p.UseIteration(ctx, id)
	if err != nil {
		return SelectedIteration{}, fmt.Errorf("iteration imported but selection failed: %w", err)
	}
	return selected, nil
}
func (p onesIterations) ImportIteration(ctx context.Context, id string, design, tasks []byte) (SelectedIteration, error) {
	return SelectedIteration{}, fmt.Errorf("selected provider does not support direct iteration import")
}

func (p fileIterations) Hashes(ctx context.Context, id string) (application.ModuleHashes, error) {
	state, err := workspace.Discover(p.root, p.root)
	if err != nil {
		return application.ModuleHashes{}, err
	}
	return application.ReadModuleHashes(ctx, state, id)
}
func (p onesIterations) Hashes(ctx context.Context, id string) (application.ModuleHashes, error) {
	state, err := workspace.Discover(p.root, p.root)
	if err != nil {
		return application.ModuleHashes{}, err
	}
	return application.ReadModuleHashes(ctx, state, id)
}
func (p fileIterations) ReplaceDesign(ctx context.Context, id string, opts PlanOptions) error {
	state, err := workspace.Discover(p.root, p.root)
	if err != nil {
		return err
	}
	return application.ReplaceDesign(ctx, state, id, opts.Design, opts.Tasks, opts.ExpectedDesignHash, opts.ExpectedTasksHash)
}
func (p onesIterations) ReplaceDesign(ctx context.Context, id string, opts PlanOptions) error {
	state, err := workspace.Discover(p.root, p.root)
	if err != nil {
		return err
	}
	if err = application.ReplaceDesign(ctx, state, id, opts.Design, opts.Tasks, opts.ExpectedDesignHash, opts.ExpectedTasksHash); err != nil {
		return err
	}
	return p.afterPlan(ctx, state, id, opts.Tasks)
}
