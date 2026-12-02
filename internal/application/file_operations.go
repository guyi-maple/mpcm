package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"gopkg.in/yaml.v3"
	pcmcontext "mpcm/internal/context"
	"mpcm/internal/domain"
	"mpcm/internal/repository"
	"sort"
	"strings"
	"time"
)

var ErrBudget = errors.New("context budget exceeded")
var ErrNotReady = errors.New("task is not ready")
var ErrLeaseConflict = errors.New("task lease conflict")
var ErrInvalidTransition = errors.New("invalid task transition")

type VersionConflict struct{ Current int }

func (e *VersionConflict) Error() string { return "task version has changed" }
func (e *VersionConflict) Unwrap() error { return ErrConflict }

type TaskChange struct {
	ID          string `json:"id"`
	Status      string `json:"status"`
	Version     int    `json:"version"`
	LeaseUntil  string `json:"leaseUntil,omitempty"`
	ContextHash string `json:"contextHash,omitempty"`
	SessionID   string `json:"sessionId,omitempty"`
}

func nowUTC() string { return time.Now().UTC().Format(time.RFC3339Nano) }
func taskMap(ts []domain.StoredTask) map[string]domain.StoredTask {
	m := map[string]domain.StoredTask{}
	for _, t := range ts {
		m[t.ID] = t
	}
	return m
}
func ctxHash(root string, t domain.StoredTask, all []domain.StoredTask) string {
	p, _, _ := repository.ReadProject(root)
	b, _ := json.Marshal([]any{p.ID, t.Task, t.DesignRefs})
	return "sha256:" + hash(b)
}
func Claim(ctx context.Context, root, id, actor string, lease time.Duration) (TaskChange, error) {
	if strings.TrimSpace(actor) == "" || lease <= 0 || lease > 24*time.Hour {
		return TaskChange{}, fmt.Errorf("invalid actor or lease")
	}
	s, e := repository.OpenFileSession(ctx, root)
	if e != nil {
		return TaskChange{}, e
	}
	defer s.Close()
	all, sec, e := load(root)
	if e != nil {
		return TaskChange{}, e
	}
	m := taskMap(all)
	t, ok := m[id]
	if !ok {
		return TaskChange{}, fmt.Errorf("task not found: %s", id)
	}
	if !ready(t, m, sec) {
		return TaskChange{}, ErrNotReady
	}
	t.State.Status = "running"
	t.State.Version++
	t.State.Owner = actor
	t.State.SessionID = fmt.Sprintf("%x", time.Now().UnixNano())
	t.State.LeaseUntil = time.Now().UTC().Add(lease).Format(time.RFC3339Nano)
	t.State.UpdatedAt = nowUTC()
	t.State.AcceptedContextHash = ctxHash(root, t, all)
	return TaskChange{t.ID, t.State.Status, t.State.Version, t.State.LeaseUntil, t.State.AcceptedContextHash, t.State.SessionID}, repository.WriteTask(root, t)
}
func Renew(ctx context.Context, root, id, actor string, version int, lease time.Duration) (TaskChange, error) {
	return TaskChange{}, fmt.Errorf("renew requires session ID; use task update")
}
func RecoverTask(ctx context.Context, root, id, actor, reason string) (TaskChange, error) {
	s, e := repository.OpenFileSession(ctx, root)
	if e != nil {
		return TaskChange{}, e
	}
	defer s.Close()
	all, e := repository.AllTasks(root)
	if e != nil {
		return TaskChange{}, e
	}
	for _, t := range all {
		if t.ID == id {
			u, x := time.Parse(time.RFC3339Nano, t.State.LeaseUntil)
			if t.State.Status != "running" || x != nil || u.After(time.Now()) {
				return TaskChange{}, ErrLeaseConflict
			}
			t.State.Status = "pending"
			t.State.Version++
			t.State.Owner = ""
			t.State.SessionID = ""
			t.State.LeaseUntil = ""
			t.State.Reason = reason
			t.State.UpdatedAt = nowUTC()
			return TaskChange{ID: id, Status: "pending", Version: t.State.Version}, repository.WriteTask(root, t)
		}
	}
	return TaskChange{}, fmt.Errorf("task not found")
}

type NextResult struct {
	Items          []TaskSummary  `json:"items"`
	BlockedReasons map[string]int `json:"blockedReasons"`
}

func NextTasks(ctx context.Context, root, module string, limit int) (NextResult, error) {
	p, e := ListTasks(ctx, root, module, "pending", 200, "")
	if e != nil {
		return NextResult{}, e
	}
	r := NextResult{Items: []TaskSummary{}, BlockedReasons: map[string]int{"dependencies": 0, "references": 0}}
	for _, x := range p.Items {
		if x.Ready {
			r.Items = append(r.Items, x)
		} else {
			r.BlockedReasons["dependencies"]++
		}
	}
	sort.Slice(r.Items, func(i, j int) bool { return r.Items[i].ID < r.Items[j].ID })
	if len(r.Items) > limit {
		r.Items = r.Items[:limit]
	}
	return r, nil
}

type UpdateRequest struct {
	ID, Module, Status string
	Version            int
	Actor, Reason      string
	Evidence           []byte
}

func UpdateTasks(ctx context.Context, root string, updates []UpdateRequest) ([]TaskChange, error) {
	s, e := repository.OpenFileSession(ctx, root)
	if e != nil {
		return nil, e
	}
	defer s.Close()
	all, e := repository.AllTasks(root)
	if e != nil {
		return nil, e
	}
	m := taskMap(all)
	out := make([]TaskChange, 0, len(updates))
	for _, u := range updates {
		t, ok := m[u.ID]
		if !ok {
			return nil, fmt.Errorf("task not found: %s", u.ID)
		}
		if t.State.Version != u.Version {
			return nil, &VersionConflict{t.State.Version}
		}
		if u.Module != "" && u.Module != t.ModuleID {
			return nil, fmt.Errorf("task module mismatch")
		}
		valid := t.State.Status == "running" && (u.Status == "review" || u.Status == "blocked" || u.Status == "failed" || u.Status == "pending") || t.State.Status == "review" && (u.Status == "running" || u.Status == "completed") || (t.State.Status == "blocked" || t.State.Status == "failed" || t.State.Status == "completed") && u.Status == "pending"
		if !valid {
			return nil, ErrInvalidTransition
		}
		if (u.Status == "blocked" || u.Status == "failed" || t.State.Status == "completed") && strings.TrimSpace(u.Reason) == "" {
			return nil, fmt.Errorf("reason required")
		}
		if t.State.Status == "running" && t.State.Owner != u.Actor {
			return nil, ErrLeaseConflict
		}
		if u.Status == "review" {
			if len(u.Evidence) == 0 {
				return nil, fmt.Errorf("evidence required")
			}
			var v any
			if yaml.Unmarshal(u.Evidence, &v) != nil {
				return nil, fmt.Errorf("invalid evidence")
			}
			t.State.Evidence = v
		}
		t.State.Status = u.Status
		t.State.Version++
		t.State.Reason = u.Reason
		t.State.UpdatedAt = nowUTC()
		if u.Status != "running" && u.Status != "review" {
			t.State.Owner = ""
			t.State.SessionID = ""
			t.State.LeaseUntil = ""
		}
		if e = repository.WriteTask(root, t); e != nil {
			return nil, e
		}
		out = append(out, TaskChange{ID: t.ID, Status: t.State.Status, Version: t.State.Version})
	}
	return out, nil
}

type DesignResult struct {
	Module   string               `json:"module"`
	Sections []pcmcontext.Section `json:"sections,omitempty"`
	Section  *pcmcontext.Section  `json:"section,omitempty"`
	Content  string               `json:"content,omitempty"`
}

func ReadDesign(ctx context.Context, root, module, section string, list, full bool) (DesignResult, error) {
	b, e := repository.ReadDesignFile(root, module)
	if e != nil {
		return DesignResult{}, e
	}
	ss, e := pcmcontext.Sections(b)
	if e != nil {
		return DesignResult{}, e
	}
	r := DesignResult{Module: module}
	if list {
		r.Sections = ss
		return r, nil
	}
	if full {
		r.Content = string(b)
		return r, nil
	}
	for _, x := range ss {
		if x.ID == section {
			r.Section = &x
			r.Content = string(b[x.Start:x.End])
			return r, nil
		}
	}
	return r, fmt.Errorf("section not found")
}

type ContextSection struct {
	Module  string   `json:"module"`
	Section string   `json:"section"`
	Hash    string   `json:"hash"`
	Content string   `json:"content"`
	TaskIDs []string `json:"taskIds"`
}
type ContextDependency struct {
	ID     string `json:"id"`
	Status string `json:"status"`
}
type TaskContext struct {
	TaskID       string              `json:"taskId"`
	Project      map[string]any      `json:"project"`
	Task         domain.Task         `json:"task"`
	Sections     []ContextSection    `json:"sections"`
	Dependencies []ContextDependency `json:"dependencies"`
	Budget       map[string]any      `json:"budget"`
	Omitted      []string            `json:"omitted"`
	ContextHash  string              `json:"contextHash"`
}

func BuildContext(ctx context.Context, root, id string, max int) (TaskContext, error) {
	d, e := GetTask(ctx, root, id)
	if e != nil {
		return TaskContext{}, e
	}
	p, _, e := repository.ReadProject(root)
	if e != nil {
		return TaskContext{}, e
	}
	o := TaskContext{TaskID: id, Project: map[string]any{"objective": p.Objective, "constraints": p.Constraints, "technology": p.Technology}, Task: d.Task, Sections: []ContextSection{}, Dependencies: []ContextDependency{}, Omitted: []string{}, ContextHash: ctxHash(root, domain.StoredTask{Task: d.Task}, nil)}
	all, e := repository.AllTasks(root)
	if e != nil {
		return o, e
	}
	m := taskMap(all)
	for _, dep := range d.Task.Dependencies {
		if x, ok := m[dep]; ok {
			o.Dependencies = append(o.Dependencies, ContextDependency{dep, x.State.Status})
		}
	}
	for _, ref := range d.Task.DesignRefs {
		b, _ := repository.ReadDesignFile(root, ref.Module)
		ss, _ := pcmcontext.Sections(b)
		for _, x := range ss {
			if x.ID == ref.Section {
				o.Sections = append(o.Sections, ContextSection{ref.Module, x.ID, x.Hash, string(b[x.Start:x.End]), []string{id}})
			}
		}
	}
	raw, _ := json.Marshal(o)
	o.Budget = map[string]any{"requested": max, "estimated": len(raw), "method": "utf8-byte-proxy", "complete": len(raw) <= max}
	if len(raw) > max {
		return o, ErrBudget
	}
	return o, nil
}
func ReplaceDesign(ctx context.Context, root, module string, design, tasks []byte, designHash, tasksHash string) error {
	return fmt.Errorf("replace-design is not supported during file-store migration")
}
func Validate(ctx context.Context, root string) error {
	p, _, e := repository.ReadProject(root)
	if e != nil {
		return e
	}
	all, e := repository.AllTasks(root)
	if e != nil {
		return e
	}
	m := taskMap(all)
	for _, t := range all {
		for _, d := range t.Dependencies {
			if _, ok := m[d]; !ok {
				return fmt.Errorf("unresolved task dependency %s", d)
			}
		}
		for _, r := range t.DesignRefs {
			b, e := repository.ReadDesignFile(root, r.Module)
			if e != nil {
				return e
			}
			ss, e := pcmcontext.Sections(b)
			if e != nil {
				return e
			}
			ok := false
			for _, x := range ss {
				if x.ID == r.Section {
					ok = true
				}
			}
			if !ok {
				return fmt.Errorf("unresolved design reference %s/%s", r.Module, r.Section)
			}
		}
	}
	_ = p
	return nil
}
