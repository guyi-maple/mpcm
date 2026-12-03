package application

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"gopkg.in/yaml.v3"
	pcmcontext "mpcm/internal/context"
	"mpcm/internal/domain"
	"mpcm/internal/output"
	"mpcm/internal/repository"
	"path/filepath"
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
	if t.Assignee != "" {
		user, err := readCurrentUser(root)
		if err != nil {
			return TaskChange{}, fmt.Errorf("task %s requires current user %q: %w", id, t.Assignee, err)
		}
		if user != t.Assignee {
			return TaskChange{}, fmt.Errorf("task %s is assigned to %q; current user is %q", id, t.Assignee, user)
		}
	}
	if !ready(t, m, sec) {
		return TaskChange{}, ErrNotReady
	}
	token := make([]byte, 16)
	if _, err := rand.Read(token); err != nil {
		return TaskChange{}, err
	}
	t.State.Status = "running"
	t.State.Version++
	t.State.Owner = actor
	t.State.SessionID = hex.EncodeToString(token)
	t.State.LeaseUntil = time.Now().UTC().Add(lease).Format(time.RFC3339Nano)
	t.State.UpdatedAt = nowUTC()
	assembled, err := assembleContext(root, t, all)
	if err != nil {
		return TaskChange{}, err
	}
	t.State.AcceptedContextHash = assembled.ContextHash
	return TaskChange{t.ID, t.State.Status, t.State.Version, t.State.LeaseUntil, t.State.AcceptedContextHash, t.State.SessionID}, repository.WriteTask(root, t)
}
func Renew(ctx context.Context, root, id, actor, session string, version int, lease time.Duration) (TaskChange, error) {
	if strings.TrimSpace(actor) == "" || session == "" || lease <= 0 || lease > 24*time.Hour {
		return TaskChange{}, fmt.Errorf("invalid actor, session or lease")
	}
	lock, err := repository.OpenFileSession(ctx, root)
	if err != nil {
		return TaskChange{}, err
	}
	defer lock.Close()
	all, err := repository.AllTasks(root)
	if err != nil {
		return TaskChange{}, err
	}
	for _, t := range all {
		if t.ID != id {
			continue
		}
		if t.State.Version != version {
			return TaskChange{}, &VersionConflict{t.State.Version}
		}
		if !ownsActiveLease(t, actor, session) {
			return TaskChange{}, ErrLeaseConflict
		}
		t.State.Version++
		t.State.UpdatedAt = nowUTC()
		t.State.LeaseUntil = time.Now().UTC().Add(lease).Format(time.RFC3339Nano)
		return TaskChange{ID: id, Status: t.State.Status, Version: t.State.Version, LeaseUntil: t.State.LeaseUntil, SessionID: t.State.SessionID}, repository.WriteTask(root, t)
	}
	return TaskChange{}, fmt.Errorf("task not found: %s", id)
}

// 过期租约不能继续修改，必须显式回收，避免误把旧会话当作仍有效。
func ownsActiveLease(t domain.StoredTask, actor, session string) bool {
	until, err := time.Parse(time.RFC3339Nano, t.State.LeaseUntil)
	return (t.State.Status == "running" || t.State.Status == "review") && err == nil && until.After(time.Now()) && t.State.Owner == actor && t.State.SessionID != "" && t.State.SessionID == session
}
func RecoverTask(ctx context.Context, root, id, actor, reason string) (TaskChange, error) {
	if strings.TrimSpace(actor) == "" || strings.TrimSpace(reason) == "" {
		return TaskChange{}, fmt.Errorf("actor and reason required")
	}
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
			if (t.State.Status != "running" && t.State.Status != "review") || x != nil || u.After(time.Now()) {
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
	if limit < 1 || limit > 200 {
		return NextResult{}, fmt.Errorf("invalid limit")
	}
	s, e := repository.OpenFileSession(ctx, root)
	if e != nil {
		return NextResult{}, e
	}
	defer s.Close()
	all, sections, e := load(root)
	if e != nil {
		return NextResult{}, e
	}
	byID := taskMap(all)
	candidates := []domain.StoredTask{}
	r := NextResult{Items: []TaskSummary{}, BlockedReasons: map[string]int{"dependencies": 0, "references": 0}}
	for _, t := range all {
		if t.State.Status != "pending" || (module != "" && t.ModuleID != module) {
			continue
		}
		depsOK, refsOK := true, true
		for _, d := range t.Dependencies {
			dep, ok := byID[d]
			if !ok || dep.State.Status != "completed" {
				depsOK = false
			}
		}
		for _, ref := range t.DesignRefs {
			if !sections[ref.Module+"/"+ref.Section] {
				refsOK = false
			}
		}
		if !depsOK {
			r.BlockedReasons["dependencies"]++
		}
		if !refsOK {
			r.BlockedReasons["references"]++
		}
		if depsOK && refsOK {
			candidates = append(candidates, t)
		}
	}
	// 排序先按优先级，再按模块和任务 ID，不能先截取分页结果。
	rank := map[string]int{"high": 0, "normal": 1, "low": 2}
	sort.Slice(candidates, func(i, j int) bool {
		a, b := candidates[i], candidates[j]
		if rank[a.Priority] != rank[b.Priority] {
			return rank[a.Priority] < rank[b.Priority]
		}
		if a.ModuleID != b.ModuleID {
			return a.ModuleID < b.ModuleID
		}
		return a.ID < b.ID
	})
	if len(candidates) > limit {
		candidates = candidates[:limit]
	}
	for _, t := range candidates {
		r.Items = append(r.Items, TaskSummary{t.ID, t.ModuleID, t.Title, t.State.Status, t.State.Version, true})
	}
	return r, nil
}

type UpdateRequest struct {
	ID, Module, Status       string
	Version                  int
	Actor, Reason, SessionID string
	Evidence                 []byte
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
	files := map[string][]byte{}
	seen := map[string]bool{}
	for _, u := range updates {
		if seen[u.ID] {
			return nil, fmt.Errorf("duplicate task update: %s", u.ID)
		}
		seen[u.ID] = true
		t, ok := m[u.ID]
		if !ok {
			return nil, fmt.Errorf("task not found: %s", u.ID)
		}
		if t.State.Version != u.Version {
			return nil, &VersionConflict{t.State.Version}
		}
		if u.Module != "" && u.Module != t.ModuleID {
			return nil, fmt.Errorf("task iteration mismatch")
		}
		valid := t.State.Status == "running" && (u.Status == "review" || u.Status == "blocked" || u.Status == "failed" || u.Status == "pending") || t.State.Status == "review" && (u.Status == "running" || u.Status == "completed") || (t.State.Status == "blocked" || t.State.Status == "failed" || t.State.Status == "completed") && u.Status == "pending"
		if !valid {
			return nil, ErrInvalidTransition
		}
		if (u.Status == "blocked" || u.Status == "failed" || t.State.Status == "completed") && strings.TrimSpace(u.Reason) == "" {
			return nil, fmt.Errorf("reason required")
		}
		if (t.State.Status == "running" || t.State.Status == "review") && !ownsActiveLease(t, u.Actor, u.SessionID) {
			return nil, ErrLeaseConflict
		}
		if u.Status == "review" {
			if _, err := parseEvidence(u.Evidence, t, false); err != nil {
				return nil, err
			}
			var v any
			if err := yaml.Unmarshal(u.Evidence, &v); err != nil {
				return nil, err
			}
			t.State.Evidence = v
		}
		if u.Status == "completed" {
			current, err := assembleContext(root, t, all)
			if err != nil {
				return nil, err
			}
			if current.ContextHash != t.State.AcceptedContextHash {
				return nil, fmt.Errorf("%w: task context changed since claim", ErrConflict)
			}
			data, err := yaml.Marshal(t.State.Evidence)
			if err != nil {
				return nil, err
			}
			if _, err = parseEvidence(data, t, true); err != nil {
				return nil, err
			}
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
		data, err := yaml.Marshal(t)
		if err != nil {
			return nil, err
		}
		files[repository.TaskPath(root, t.ModuleID, t.ID)] = data
		m[t.ID] = t
		out = append(out, TaskChange{ID: t.ID, Status: t.State.Status, Version: t.State.Version})
	}
	// 批量更新须根据所有请求的最终状态校验依赖，不能依赖输入顺序。
	for _, u := range updates {
		if u.Status == "completed" {
			for _, dep := range m[u.ID].Dependencies {
				if d, ok := m[dep]; !ok || d.State.Status != "completed" {
					return nil, ErrNotReady
				}
			}
		}
	}
	if e = repository.WriteFiles(root, files); e != nil {
		return nil, e
	}
	return out, nil
}

type DesignResult struct {
	Module   string               `json:"iteration"`
	Sections []pcmcontext.Section `json:"sections,omitempty"`
	Section  *pcmcontext.Section  `json:"section,omitempty"`
	Content  string               `json:"content,omitempty"`
}

func ReadDesign(ctx context.Context, root, module, section string, list, full bool) (DesignResult, error) {
	s, err := repository.OpenFileSession(ctx, root)
	if err != nil {
		return DesignResult{}, err
	}
	defer s.Close()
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
	Module  string   `json:"iteration"`
	Section string   `json:"section"`
	Hash    string   `json:"hash"`
	Content string   `json:"content,omitempty"`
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

// BudgetError 包含完整输出所需的 UTF-8 字节数估计。
type BudgetError struct {
	Required int
	Limit    int
}

func (e *BudgetError) Error() string {
	return fmt.Sprintf("context budget exceeded: need %d bytes, limit %d", e.Required, e.Limit)
}
func (e *BudgetError) Unwrap() error { return ErrBudget }

// assembleContext 在工作区锁内读取当前任务及直接依赖的必要章节。
func assembleContext(root string, t domain.StoredTask, all []domain.StoredTask) (TaskContext, error) {
	p, _, err := repository.ReadProject(root)
	if err != nil {
		return TaskContext{}, err
	}
	o := TaskContext{TaskID: t.ID, Project: map[string]any{"objective": p.Objective, "constraints": p.Constraints, "technology": p.Technology}, Task: t.Task, Sections: []ContextSection{}, Dependencies: []ContextDependency{}, Omitted: []string{}}
	byID := taskMap(all)
	sources := []domain.StoredTask{t}
	for _, id := range t.Dependencies {
		dep, ok := byID[id]
		if !ok {
			return o, fmt.Errorf("unresolved task dependency %s", id)
		}
		o.Dependencies = append(o.Dependencies, ContextDependency{id, dep.State.Status})
		sources = append(sources, dep)
	}
	// 同一章节只读取一次，并记录当前任务和直接依赖各自的引用来源。
	refs := map[string]int{}
	designCache := map[string][]byte{}
	sectionCache := map[string]map[string]pcmcontext.Section{}
	for _, task := range sources {
		for _, ref := range task.DesignRefs {
			key := ref.Module + "/" + ref.Section
			if ix, ok := refs[key]; ok {
				o.Sections[ix].TaskIDs = append(o.Sections[ix].TaskIDs, task.ID)
				continue
			}
			if _, ok := designCache[ref.Module]; !ok {
				data, e := repository.ReadDesignFile(root, ref.Module)
				if e != nil {
					return o, e
				}
				sections, e := pcmcontext.Sections(data)
				if e != nil {
					return o, e
				}
				designCache[ref.Module] = data
				sectionCache[ref.Module] = map[string]pcmcontext.Section{}
				for _, sec := range sections {
					sectionCache[ref.Module][sec.ID] = sec
				}
			}
			sec, ok := sectionCache[ref.Module][ref.Section]
			if !ok {
				return o, fmt.Errorf("unresolved design reference %s", key)
			}
			data := designCache[ref.Module]
			refs[key] = len(o.Sections)
			o.Sections = append(o.Sections, ContextSection{ref.Module, sec.ID, sec.Hash, string(data[sec.Start:sec.End]), []string{task.ID}})
		}
	}
	// 哈希只包含定义和设计内容，不包含可变的运行状态或预算。
	definitions := make([]domain.Task, 0, len(sources))
	for _, item := range sources {
		definitions = append(definitions, item.Task)
	}
	canonical, err := json.Marshal(struct {
		Project  domain.Project   `json:"project"`
		Tasks    []domain.Task    `json:"tasks"`
		Sections []ContextSection `json:"sections"`
	}{p, definitions, o.Sections})
	if err != nil {
		return o, err
	}
	o.ContextHash = "sha256:" + hash(canonical)
	return o, nil
}
func BuildContext(ctx context.Context, root, id string, max int) (TaskContext, error) {
	return BuildContextIncremental(ctx, root, id, max, nil)
}

// BuildContextIncremental 仅在调用者显式确认持有旧内容后使用清单。
func BuildContextIncremental(ctx context.Context, root, id string, max int, known map[string]string) (TaskContext, error) {
	if max < 1 {
		return TaskContext{}, fmt.Errorf("max-tokens must be positive")
	}
	lock, err := repository.OpenFileSession(ctx, root)
	if err != nil {
		return TaskContext{}, err
	}
	defer lock.Close()
	all, err := repository.AllTasks(root)
	if err != nil {
		return TaskContext{}, err
	}
	t, ok := taskMap(all)[id]
	if !ok {
		return TaskContext{}, fmt.Errorf("task not found: %s", id)
	}
	o, err := assembleContext(root, t, all)
	if err != nil {
		return o, err
	}
	for i := range o.Sections {
		sec := &o.Sections[i]
		key := sec.Module + "/" + sec.Section
		if known[key] != "" && known[key] == sec.Hash {
			sec.Content = ""
			o.Omitted = append(o.Omitted, key)
		}
	}
	// 序列化整个响应并反复计算，直到 estimated 自身的位数稳定。
	estimated := 0
	for {
		o.Budget = map[string]any{"requested": max, "estimated": estimated, "method": "utf8-byte-proxy", "complete": true}
		var buf bytes.Buffer
		if err = output.Write(&buf, output.Response{OK: true, Data: o}); err != nil {
			return o, err
		}
		n := buf.Len()
		if n == estimated {
			break
		}
		estimated = n
	}
	if estimated > max {
		return o, &BudgetError{Required: estimated, Limit: max}
	}
	return o, nil
}

type ModuleHashes struct {
	DesignHash string `json:"designHash"`
	TasksHash  string `json:"tasksHash"`
}

func moduleHashes(root, module string) (ModuleHashes, []domain.StoredTask, error) {
	design, err := repository.ReadDesignFile(root, module)
	if err != nil {
		return ModuleHashes{}, nil, err
	}
	old, err := repository.ReadModuleTasks(root, module)
	if err != nil {
		return ModuleHashes{}, nil, err
	}
	defs := domain.TaskFile{SchemaVersion: 1, ModuleID: module, Tasks: []domain.Task{}}
	for _, t := range old {
		defs.Tasks = append(defs.Tasks, t.Task)
	}
	canonical, err := yaml.Marshal(defs)
	if err != nil {
		return ModuleHashes{}, nil, err
	}
	return ModuleHashes{repository.Hash(design), repository.Hash(canonical)}, old, nil
}

func ReadModuleHashes(ctx context.Context, root, module string) (ModuleHashes, error) {
	s, err := repository.OpenFileSession(ctx, root)
	if err != nil {
		return ModuleHashes{}, err
	}
	defer s.Close()
	hashes, _, err := moduleHashes(root, module)
	return hashes, err
}

func ReplaceDesign(ctx context.Context, root, module string, design, tasks []byte, designHash, tasksHash string) error {
	if len(design) > domain.MaxInputBytes {
		return fmt.Errorf("design file too large")
	}
	tf, err := domain.ParseTasks(tasks)
	if err != nil {
		return err
	}
	if tf.ModuleID != module {
		return fmt.Errorf("iteration id mismatch")
	}
	sections, err := pcmcontext.Sections(design)
	if err != nil {
		return err
	}
	s, err := repository.OpenFileSession(ctx, root)
	if err != nil {
		return err
	}
	defer s.Close()
	hashes, old, err := moduleHashes(root, module)
	if err != nil {
		return err
	}
	byID := map[string]domain.StoredTask{}
	for _, t := range old {
		byID[t.ID] = t
	}
	if designHash != hashes.DesignHash || tasksHash != hashes.TasksHash {
		return ErrConflict
	}
	if len(tf.Tasks) != len(old) {
		return fmt.Errorf("replacement must preserve task IDs")
	}
	all, err := repository.AllTasks(root)
	if err != nil {
		return err
	}
	newTasks := map[string]domain.Task{}
	for _, t := range tf.Tasks {
		previous, ok := byID[t.ID]
		if !ok {
			return fmt.Errorf("replacement must preserve task IDs")
		}
		priorDefinition := previous.Task
		priorDefinition.DesignRefs = t.DesignRefs
		priorBytes, err := yaml.Marshal(priorDefinition)
		if err != nil {
			return err
		}
		newBytes, err := yaml.Marshal(t)
		if err != nil {
			return err
		}
		if !bytes.Equal(priorBytes, newBytes) {
			return fmt.Errorf("replacement may only change design references for task %s", t.ID)
		}
		newTasks[t.ID] = t
	}
	ids := map[string]bool{}
	for _, sec := range sections {
		ids[sec.ID] = true
	}
	for _, stored := range all {
		t := stored.Task
		if stored.ModuleID == module {
			t = newTasks[t.ID]
		}
		for _, ref := range t.DesignRefs {
			if ref.Module == module {
				if !ids[ref.Section] {
					return fmt.Errorf("unresolved design reference %s/%s", module, ref.Section)
				}
			} else {
				b, e := repository.ReadDesignFile(root, ref.Module)
				if e != nil {
					return e
				}
				ss, e := pcmcontext.Sections(b)
				if e != nil {
					return e
				}
				found := false
				for _, sec := range ss {
					if sec.ID == ref.Section {
						found = true
					}
				}
				if !found {
					return fmt.Errorf("unresolved design reference %s/%s", ref.Module, ref.Section)
				}
			}
		}
		for _, dep := range t.Dependencies {
			found := false
			for _, other := range all {
				if other.ID == dep {
					found = true
				}
			}
			if !found {
				return fmt.Errorf("unresolved task dependency %s", dep)
			}
		}
	}
	index := repository.TaskIndex{SchemaVersion: 1, ModuleID: module, Tasks: []repository.TaskIndexItem{}}
	files := map[string][]byte{filepath.Join(repository.ModuleDir(root, module), "design.md"): design}
	for _, t := range tf.Tasks {
		st := byID[t.ID]
		st.Task = t
		b, e := yaml.Marshal(st)
		if e != nil {
			return e
		}
		files[repository.TaskPath(root, module, t.ID)] = b
		index.Tasks = append(index.Tasks, repository.TaskIndexItem{ID: t.ID, Title: t.Title})
	}
	b, err := yaml.Marshal(index)
	if err != nil {
		return err
	}
	files[filepath.Join(repository.ModuleDir(root, module), "tasks.yaml")] = b
	return repository.WriteFiles(root, files)
}
func Validate(ctx context.Context, root string) error {
	s, err := repository.OpenFileSession(ctx, root)
	if err != nil {
		return err
	}
	defer s.Close()
	return validateUnlocked(root)
}

func validateUnlocked(root string) error {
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
		seenParents := map[string]bool{}
		for id := t.ID; id != ""; {
			if seenParents[id] {
				return fmt.Errorf("task parent cycle involving %s", id)
			}
			seenParents[id] = true
			parent, ok := m[id]
			if !ok {
				break
			}
			id = parent.ParentID
		}
		if t.ParentID != "" {
			parent, ok := m[t.ParentID]
			if !ok {
				return fmt.Errorf("unresolved parent %s for task %s", t.ParentID, t.ID)
			}
			if parent.ModuleID != t.ModuleID {
				return fmt.Errorf("parent of task %s must be in the same iteration", t.ID)
			}
		}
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
