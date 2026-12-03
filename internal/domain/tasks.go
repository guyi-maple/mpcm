package domain

import (
	"bytes"
	"fmt"
	"io"
	"strings"

	"gopkg.in/yaml.v3"
)

type DesignRef struct {
	Module  string `yaml:"iteration" json:"iteration"`
	Section string `yaml:"section" json:"section"`
}
type Task struct {
	ID string `yaml:"id" json:"id"`
	// ParentID 为空表示顶层任务；非空表示该任务属于指定父任务。
	RemoteParentID     string      `yaml:"remoteParentId,omitempty" json:"remoteParentId,omitempty"`
	ParentID           string      `yaml:"parentId,omitempty" json:"parentId,omitempty"`
	Title              string      `yaml:"title" json:"title"`
	Description        string      `yaml:"description" json:"description"`
	Priority           string      `yaml:"priority" json:"priority"`
	Assignee           string      `yaml:"assignee,omitempty" json:"assignee,omitempty"`
	Dependencies       []string    `yaml:"dependencies" json:"dependencies"`
	DesignRefs         []DesignRef `yaml:"designRefs" json:"designRefs"`
	Scope              []string    `yaml:"scope,omitempty" json:"scope,omitempty"`
	ForbiddenScope     []string    `yaml:"forbiddenScope,omitempty" json:"forbiddenScope,omitempty"`
	AcceptanceCriteria []string    `yaml:"acceptanceCriteria" json:"acceptanceCriteria"`
}
type TaskFile struct {
	SchemaVersion int    `yaml:"schemaVersion"`
	ModuleID      string `yaml:"iterationId"`
	Tasks         []Task `yaml:"tasks"`
}

// TaskState is persisted together with a task definition in task-<id>.yaml.
// Keeping state here makes a workspace copy self contained.
type TaskState struct {
	Status              string      `yaml:"status" json:"status"`
	Version             int         `yaml:"version" json:"version"`
	UpdatedAt           string      `yaml:"updatedAt" json:"updatedAt"`
	Owner               string      `yaml:"owner,omitempty" json:"owner,omitempty"`
	SessionID           string      `yaml:"sessionId,omitempty" json:"sessionId,omitempty"`
	LeaseUntil          string      `yaml:"leaseUntil,omitempty" json:"leaseUntil,omitempty"`
	Reason              string      `yaml:"reason,omitempty" json:"reason,omitempty"`
	AcceptedContextHash string      `yaml:"acceptedContextHash,omitempty" json:"acceptedContextHash,omitempty"`
	Evidence            interface{} `yaml:"evidence,omitempty" json:"evidence,omitempty"`
}

// StoredTask is the authoritative on-disk task record.
type StoredTask struct {
	SchemaVersion int    `yaml:"schemaVersion" json:"schemaVersion"`
	ModuleID      string `yaml:"iterationId" json:"iterationId"`
	Task          `yaml:",inline" json:",inline"`
	State         TaskState `yaml:"state" json:"state"`
}

// ParseTasks 在建索引前验证任务定义；跨模块依赖留待导入时解析。
func ParseTasks(data []byte) (TaskFile, error) {
	var result TaskFile
	if len(data) > MaxInputBytes {
		return result, fmt.Errorf("task file too large")
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	var doc yaml.Node
	if err := dec.Decode(&doc); err != nil {
		return result, err
	}
	var extra yaml.Node
	if err := dec.Decode(&extra); err != io.EOF {
		return result, fmt.Errorf("multiple YAML documents are not allowed")
	}
	if err := checkNode(&doc); err != nil {
		return result, err
	}
	if len(doc.Content) != 1 || doc.Content[0].Kind != yaml.MappingNode {
		return result, fmt.Errorf("task file must be a mapping")
	}
	n := doc.Content[0]
	if err := requireKeys(n, "schemaVersion", "iterationId", "tasks"); err != nil {
		return result, err
	}
	if err := stringNode(mappingValue(n, "iterationId")); err != nil {
		return result, err
	}
	tasks := mappingValue(n, "tasks")
	if tasks.Kind != yaml.SequenceNode {
		return result, fmt.Errorf("tasks must be a sequence")
	}
	for _, item := range tasks.Content {
		if item.Kind != yaml.MappingNode {
			return result, fmt.Errorf("task must be a mapping")
		}
		if err := requireKeys(item, "id", "title", "description", "designRefs", "acceptanceCriteria"); err != nil {
			return result, err
		}
		for _, key := range []string{"id", "parentId", "remoteParentId", "title", "description", "priority", "assignee"} {
			v := mappingValue(item, key)
			if v != nil {
				if err := stringNode(v); err != nil {
					return result, fmt.Errorf("%s: %w", key, err)
				}
			}
		}
		for _, key := range []string{"dependencies", "scope", "forbiddenScope", "acceptanceCriteria"} {
			v := mappingValue(item, key)
			if v != nil {
				if v.Kind != yaml.SequenceNode {
					return result, fmt.Errorf("%s must be a sequence", key)
				}
				for _, x := range v.Content {
					if err := stringNode(x); err != nil {
						return result, fmt.Errorf("%s: %w", key, err)
					}
				}
			}
		}
		refs := mappingValue(item, "designRefs")
		if refs.Kind != yaml.SequenceNode {
			return result, fmt.Errorf("designRefs must be a sequence")
		}
		for _, ref := range refs.Content {
			if ref.Kind != yaml.MappingNode {
				return result, fmt.Errorf("design reference must be a mapping")
			}
			if err := requireKeys(ref, "iteration", "section"); err != nil {
				return result, err
			}
			for _, key := range []string{"iteration", "section"} {
				if err := stringNode(mappingValue(ref, key)); err != nil {
					return result, err
				}
			}
		}
	}
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)
	if err := decoder.Decode(&result); err != nil {
		return result, err
	}
	if result.SchemaVersion != 1 || !validID.MatchString(result.ModuleID) {
		return result, fmt.Errorf("invalid schema version or iteration id")
	}
	seen := map[string]bool{}
	for i := range result.Tasks {
		task := &result.Tasks[i]
		if !validID.MatchString(task.ID) || strings.TrimSpace(task.Title) == "" || strings.TrimSpace(task.Description) == "" {
			return result, fmt.Errorf("invalid task id, title or description")
		}
		if task.RemoteParentID != "" && (!validID.MatchString(task.RemoteParentID) || task.RemoteParentID == task.ID || task.ParentID != "") {
			return result, fmt.Errorf("invalid remote parent for %s", task.ID)
		}
		if task.ParentID != "" && (!validID.MatchString(task.ParentID) || task.ParentID == task.ID) {
			return result, fmt.Errorf("invalid parent for %s", task.ID)
		}
		if task.Assignee != strings.TrimSpace(task.Assignee) {
			return result, fmt.Errorf("invalid assignee for %s", task.ID)
		}
		if seen[task.ID] {
			return result, fmt.Errorf("duplicate task %s", task.ID)
		}
		seen[task.ID] = true
		if task.Priority == "" {
			task.Priority = "normal"
		}
		if task.Priority != "high" && task.Priority != "normal" && task.Priority != "low" {
			return result, fmt.Errorf("invalid priority for %s", task.ID)
		}
		deps := map[string]bool{}
		for _, d := range task.Dependencies {
			if !validID.MatchString(d) || deps[d] {
				return result, fmt.Errorf("invalid dependency %s", d)
			}
			deps[d] = true
		}
		refs := map[DesignRef]bool{}
		for _, r := range task.DesignRefs {
			if !validID.MatchString(r.Module) || !validID.MatchString(r.Section) || refs[r] {
				return result, fmt.Errorf("invalid design reference")
			}
			refs[r] = true
		}
		for _, c := range task.AcceptanceCriteria {
			if strings.TrimSpace(c) == "" {
				return result, fmt.Errorf("empty acceptance criterion")
			}
		}
	}

	// 已出现的任务形成的子图也必须无环；未解析引用在导入阶段暂存。
	byID := map[string]Task{}
	for _, task := range result.Tasks {
		byID[task.ID] = task
	}
	// 只检查当前输入中可见的父链；跨文件引用由完整性校验处理。
	for _, task := range result.Tasks {
		seenParents := map[string]bool{}
		for id := task.ID; id != ""; {
			if seenParents[id] {
				return result, fmt.Errorf("task parent cycle involving %s", id)
			}
			seenParents[id] = true
			parent, ok := byID[id]
			if !ok {
				break
			}
			id = parent.ParentID
		}
	}

	states := map[string]int{}
	var stack []string
	var visit func(string) error
	visit = func(id string) error {
		if states[id] == 1 {
			i := 0
			for stack[i] != id {
				i++
			}
			return fmt.Errorf("task dependency cycle: %s", strings.Join(append(append([]string{}, stack[i:]...), id), " -> "))
		}
		if states[id] == 2 {
			return nil
		}
		states[id] = 1
		stack = append(stack, id)
		for _, dep := range byID[id].Dependencies {
			if _, ok := byID[dep]; ok {
				if err := visit(dep); err != nil {
					return err
				}
			}
		}
		stack = stack[:len(stack)-1]
		states[id] = 2
		return nil
	}
	for _, task := range result.Tasks {
		if err := visit(task.ID); err != nil {
			return result, err
		}
	}
	return result, nil
}
