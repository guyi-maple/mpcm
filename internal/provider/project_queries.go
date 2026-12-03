package provider

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"mpcm/internal/application"
	"mpcm/internal/workspace"
)

type SearchPage = application.SearchPage
type StatusSummary = application.StatusSummary

func (p fileProjects) Search(ctx context.Context, query, iteration string, limit int, cursor string) (SearchPage, error) {
	state, err := workspace.Discover(p.root, p.root)
	if err != nil {
		return SearchPage{}, err
	}
	if iteration == "" {
		if _, e := os.Lstat(filepath.Join(p.root, ".mpcm-local", "current-iteration.json")); e == nil {
			project, _, e := application.ReadProject(ctx, state)
			if e != nil {
				return SearchPage{}, e
			}
			current, e := workspace.GetCurrentIteration(p.root, "file", project.ID)
			if e != nil {
				return SearchPage{}, e
			}
			iteration = current.ID
		} else if !os.IsNotExist(e) {
			return SearchPage{}, e
		}
	}
	return application.Search(ctx, state, query, iteration, limit, cursor)
}
func (p onesProjects) Search(ctx context.Context, query, iteration string, limit int, cursor string) (SearchPage, error) {
	return SearchPage{}, fmt.Errorf("selected provider does not support project search")
}
func (p fileProjects) Status(ctx context.Context) (StatusSummary, error) {
	state, err := workspace.Discover(p.root, p.root)
	if err != nil {
		return StatusSummary{}, err
	}
	return application.Status(ctx, state)
}
func (p onesProjects) Status(ctx context.Context) (StatusSummary, error) {
	return StatusSummary{}, fmt.Errorf("selected provider does not support project status")
}
func (p fileProjects) StatusDetails(ctx context.Context, limit int, cursor string) (TaskPage, error) {
	state, err := workspace.Discover(p.root, p.root)
	if err != nil {
		return TaskPage{}, err
	}
	raw, err := application.ListTasks(ctx, state, "", "", limit, cursor)
	if err != nil {
		return TaskPage{}, err
	}
	page := TaskPage{Items: []TaskSummary{}, NextCursor: raw.NextCursor}
	for _, t := range raw.Items {
		v, ready := t.Version, t.Ready
		page.Items = append(page.Items, TaskSummary{ID: t.ID, Iteration: t.Module, Title: t.Title, Status: t.Status, Version: &v, Ready: &ready})
	}
	return page, nil
}
func (p onesProjects) StatusDetails(ctx context.Context, limit int, cursor string) (TaskPage, error) {
	return TaskPage{}, fmt.Errorf("selected provider does not support project status")
}
func validateWorkspace(ctx context.Context, root string) error {
	state, err := workspace.Discover(root, root)
	if err != nil {
		return err
	}
	return application.Validate(ctx, state)
}
func (p fileProjects) Validate(ctx context.Context) error { return validateWorkspace(ctx, p.root) }
func (p onesProjects) Validate(ctx context.Context) error { return validateWorkspace(ctx, p.root) }
