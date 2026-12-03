package application

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
	"mpcm/internal/domain"
	"mpcm/internal/repository"
)

// CreateIteration 在同一事务中创建项目条目、空任务索引和设计文档。
// 迭代和任务状态同时写入，避免留下不完整的项目条目。
func CreateIteration(ctx context.Context, root, id, name string) error {
	s, err := repository.OpenFileSession(ctx, root)
	if err != nil {
		return err
	}
	defer s.Close()
	p, raw, err := repository.ReadProject(root)
	if err != nil {
		return err
	}
	for _, m := range p.Modules {
		if m.ID == id {
			return fmt.Errorf("iteration already exists: %s", id)
		}
	}
	p.Modules = append(p.Modules, domain.Module{ID: id, Name: name, Dependencies: []string{}})
	if err = p.Validate(); err != nil {
		return err
	}
	dir := repository.ModuleDir(root, id)
	if _, err = os.Lstat(dir); err == nil {
		return fmt.Errorf("iteration directory already exists: %s", id)
	} else if !os.IsNotExist(err) {
		return err
	}
	// 保留原 project.yaml 中的注释和其他字段顺序。
	var doc yaml.Node
	if err = yaml.Unmarshal(raw, &doc); err != nil {
		return err
	}
	var modules *yaml.Node
	for i := 0; i < len(doc.Content[0].Content); i += 2 {
		if doc.Content[0].Content[i].Value == "iterations" {
			modules = doc.Content[0].Content[i+1]
			break
		}
	}
	if modules == nil {
		return fmt.Errorf("missing iterations")
	}
	var entry yaml.Node
	if err = entry.Encode(domain.Module{ID: id, Name: name, Dependencies: []string{}}); err != nil {
		return err
	}
	modules.Content = append(modules.Content, &entry)
	updated, err := yaml.Marshal(&doc)
	if err != nil {
		return err
	}
	index, err := yaml.Marshal(repository.TaskIndex{SchemaVersion: 1, ModuleID: id, Tasks: []repository.TaskIndexItem{}})
	if err != nil {
		return err
	}
	return repository.WriteFiles(root, map[string][]byte{filepath.Join(root, ".project", "project.yaml"): updated, filepath.Join(dir, "tasks.yaml"): index, filepath.Join(dir, "design.md"): []byte("# Design\n")})
}

// BindIteration 保存已经由 provider 验证的远程迭代关联。
func BindIteration(ctx context.Context, root, id, projectID, sprintID string) error {
	if projectID == "" || sprintID == "" {
		return fmt.Errorf("remote project and iteration are required")
	}
	s, err := repository.OpenFileSession(ctx, root)
	if err != nil {
		return err
	}
	defer s.Close()
	p, _, err := repository.ReadProject(root)
	if err != nil {
		return err
	}
	found := false
	for _, iteration := range p.Modules {
		if iteration.ID == id {
			found = true
			break
		}
	}
	if !found {
		return fmt.Errorf("iteration not found: %s", id)
	}
	if _, err = repository.ReadModuleTasks(root, id); err != nil {
		return err
	}
	path := filepath.Join(repository.ModuleDir(root, id), "provider.yaml")
	if _, err = os.Lstat(path); err == nil {
		return fmt.Errorf("iteration is already bound")
	} else if !os.IsNotExist(err) {
		return err
	}
	content, err := yaml.Marshal(struct {
		Provider    string `yaml:"provider"`
		ProjectID   string `yaml:"projectId"`
		IterationID string `yaml:"iterationId"`
	}{"ones.cn", projectID, sprintID})
	if err != nil {
		return err
	}
	return repository.WriteFiles(root, map[string][]byte{path: content})
}
