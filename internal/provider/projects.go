package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"mpcm/internal/application"
	"mpcm/internal/provider/ones"
	"mpcm/internal/workspace"
)

type ProjectInfo struct {
	ID          string            `json:"id"`
	Name        string            `json:"name"`
	Objective   *string           `json:"objective"`
	Technology  map[string]string `json:"technology"`
	Constraints []string          `json:"constraints"`
	Hash        *string           `json:"hash"`
}
type ProjectUpdate struct {
	ID   string `json:"id"`
	Hash string `json:"hash"`
}
type ProjectProvider interface {
	ProjectInfo(context.Context) (ProjectInfo, error)
	Initialize(context.Context, string, []byte) (InitializedProject, error)
	UpdateProject(context.Context, []byte, string) (ProjectUpdate, error)
	Search(context.Context, string, string, int, string) (SearchPage, error)
	Status(context.Context) (StatusSummary, error)
	StatusDetails(context.Context, int, string) (TaskPage, error)
	Validate(context.Context) error
}
type fileProjects struct{ root string }
type onesProjects struct{ root string }

func (p fileProjects) ProjectInfo(ctx context.Context) (ProjectInfo, error) {
	state, err := workspace.Discover(p.root, p.root)
	if err != nil {
		return ProjectInfo{}, err
	}
	value, hash, err := application.ReadProject(ctx, state)
	if err != nil {
		return ProjectInfo{}, err
	}
	objective := value.Objective
	return ProjectInfo{ID: value.ID, Name: value.Name, Objective: &objective, Technology: value.Technology, Constraints: value.Constraints, Hash: &hash}, nil
}
func (p onesProjects) ProjectInfo(ctx context.Context) (ProjectInfo, error) {
	raw, err := ones.CurrentProject(ctx, p.root)
	if err != nil {
		return ProjectInfo{}, err
	}
	var value struct {
		ID        string `json:"id"`
		ProjectID string `json:"projectID"`
		Name      string `json:"name"`
		Fields    []struct {
			ID    string          `json:"fieldID"`
			Value json.RawMessage `json:"value"`
		} `json:"built_in_fields"`
	}
	if err = json.Unmarshal(raw, &value); err != nil {
		return ProjectInfo{}, fmt.Errorf("invalid project response")
	}
	if value.ID == "" {
		value.ID = value.ProjectID
	}
	for _, field := range value.Fields {
		if field.ID == "name" {
			if err = json.Unmarshal(field.Value, &value.Name); err != nil {
				return ProjectInfo{}, fmt.Errorf("invalid project name")
			}
		}
	}
	cfg, err := ones.Load(p.root)
	if err != nil {
		return ProjectInfo{}, err
	}
	if value.ID != cfg.ProjectID || value.Name == "" {
		return ProjectInfo{}, fmt.Errorf("invalid project response")
	}
	return ProjectInfo{ID: value.ID, Name: value.Name}, nil
}

func (p fileProjects) UpdateProject(ctx context.Context, data []byte, hash string) (ProjectUpdate, error) {
	state, err := workspace.Discover(p.root, p.root)
	if err != nil {
		return ProjectUpdate{}, err
	}
	project, err := application.UpdateProject(ctx, state, data, hash)
	if err != nil {
		return ProjectUpdate{}, err
	}
	return ProjectUpdate{ID: project.ID, Hash: application.ProjectHash(data)}, nil
}
func (p onesProjects) UpdateProject(ctx context.Context, data []byte, hash string) (ProjectUpdate, error) {
	return ProjectUpdate{}, fmt.Errorf("selected provider does not support project updates")
}

type InitializedProject struct {
	ID string `json:"id"`
}

func (p fileProjects) Initialize(ctx context.Context, target string, data []byte) (InitializedProject, error) {
	project, err := application.Init(ctx, target, data)
	if err != nil {
		return InitializedProject{}, err
	}
	return InitializedProject{ID: project.ID}, nil
}
func (p onesProjects) Initialize(ctx context.Context, target string, data []byte) (InitializedProject, error) {
	return InitializedProject{}, fmt.Errorf("selected provider does not support project initialization")
}
