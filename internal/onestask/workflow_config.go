package onestask

import (
	"context"
	"encoding/json"
	"fmt"
	"mpcm/internal/core"
	"strings"
)

// WorkflowConfig 使用稳定语义键映射项目状态名称；路径按实际状态名称匹配。
type WorkflowConfig struct {
	Names       map[string]string `json:"names,omitempty"`
	Transitions map[string]string `json:"transitions,omitempty"`
	Routes      []WorkflowRoute   `json:"routes,omitempty"`
}
type WorkflowRoute struct {
	From string   `json:"from"`
	To   string   `json:"to"`
	Via  []string `json:"via"`
}

var workflowDefaults = map[string]string{"planning": "待规划", "design": "方案设计中", "approved": "方案评审通过", "development": "研发中", "development_done": "研发完成"}
var workflowDescriptions = map[string]string{"planning": "新建需求的规划阶段", "design": "需求方案设计阶段", "approved": "方案评审通过，可以领取子任务", "development": "研发进行阶段", "development_done": "需求下所有一级子任务完成"}

func (p Provider) workflowName(key string) string {
	if n := p.Workflow.Names[key]; n != "" {
		return n
	}
	return workflowDefaults[key]
}
func ParseWorkflowConfig(raw string) (WorkflowConfig, error) {
	var cfg WorkflowConfig
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
			return cfg, fmt.Errorf("invalid ONES workflow configuration: %w", err)
		}
	}
	for state, id := range cfg.Transitions {
		if (state != "doing" && state != "done") || strings.TrimSpace(id) == "" || strings.TrimSpace(id) != id {
			return cfg, fmt.Errorf("invalid ONES transition mapping %q", state)
		}
	}
	seenNames := map[string]bool{}
	for k, n := range cfg.Names {
		if _, ok := workflowDefaults[k]; !ok || strings.TrimSpace(n) == "" || strings.TrimSpace(n) != n {
			return cfg, fmt.Errorf("invalid workflow status mapping %q", k)
		}
	}
	for key, def := range workflowDefaults {
		n := cfg.Names[key]
		if n == "" {
			n = def
		}
		if seenNames[n] {
			return cfg, fmt.Errorf("workflow status name %q is used by multiple steps", n)
		}
		seenNames[n] = true
	}
	seen := map[string]bool{}
	for _, r := range cfg.Routes {
		if strings.TrimSpace(r.From) == "" || strings.TrimSpace(r.To) == "" || strings.TrimSpace(r.From) != r.From || strings.TrimSpace(r.To) != r.To || r.From == r.To {
			return cfg, fmt.Errorf("invalid workflow route")
		}
		k := r.From + "\x00" + r.To
		if seen[k] {
			return cfg, fmt.Errorf("duplicate workflow route %q to %q", r.From, r.To)
		}
		seen[k] = true
		path := map[string]bool{r.From: true, r.To: true}
		for _, v := range r.Via {
			if strings.TrimSpace(v) == "" || strings.TrimSpace(v) != v || path[v] {
				return cfg, fmt.Errorf("invalid or repeated intermediate status %q", v)
			}
			path[v] = true
		}
	}
	return cfg, nil
}
func (p Provider) SelfCheck(ctx context.Context) (core.TaskProviderCheck, error) {
	result := core.TaskProviderCheck{Provider: "ones", Issues: []string{}, Unverified: []string{}}
	if _, err := ParseWorkflowConfig(p.workflowJSON()); err != nil {
		return result, err
	}
	if err := p.ValidateTaskType(ctx); err != nil {
		return result, err
	}
	statuses, err := p.projectStatuses(ctx)
	if err != nil {
		return result, err
	}
	counts := map[string]int{}
	for _, status := range statuses {
		if status.ID != "" {
			counts[status.Name]++
		}
	}
	checkName := func(label, name string) {
		if counts[name] != 1 {
			result.Issues = append(result.Issues, fmt.Sprintf("%s: status %q has %d matches", label, name, counts[name]))
		}
	}
	for _, key := range []string{"planning", "design", "approved", "development", "development_done"} {
		checkName(key, p.workflowName(key))
	}
	for _, route := range p.Workflow.Routes {
		for _, name := range append(append([]string{route.From}, route.Via...), route.To) {
			checkName("route", name)
		}
	}

	result.Unverified = append(result.Unverified, "ONES MCP only exposes executable workflows for a specific issue in its current state; the full project workflow and other states cannot be verified without changing issues")
	return result, nil
}
func (p Provider) workflowJSON() string { b, _ := json.Marshal(p.Workflow); return string(b) }

// transitionRequirement 只执行用户明确配置的路径或已知默认路径；逐步核验，失败时报告最后成功步骤。
func (p Provider) transitionRequirement(ctx context.Context, id, target string) error {
	return p.transitionRequirementFrom(ctx, id, target, "")
}
func (p Provider) transitionRequirementFrom(ctx context.Context, id, target, expected string) error {
	var r detailResult
	if err := p.Client.Call(ctx, "get_issue_details", map[string]any{"issueID": id}, &r); err != nil {
		return err
	}
	if err := check(r.Result, r.Message); err != nil {
		return err
	}
	if r.Data.ID != id || r.Data.Project.ID != p.ProjectID || r.Data.Status.Name == "" || r.Data.Status.ID == "" || r.Data.ServerUpdateStamp == "" {
		return fmt.Errorf("invalid requirement %q", id)
	}
	typ, err := p.issueTypeByName(ctx, "需求")
	if err != nil {
		return err
	}
	if r.Data.IssueType.ID != typ {
		return fmt.Errorf("ONES issue %q is not a requirement", id)
	}
	from := r.Data.Status.Name
	targetID, err := p.requirementStatusID(ctx, target)
	if err != nil {
		return err
	}
	if expected != "" && from != expected && from != target {
		return fmt.Errorf("requirement %q status changed to %q", id, from)
	}
	if from == target {
		if r.Data.Status.ID != targetID {
			return fmt.Errorf("requirement %q status ID does not match %q", id, target)
		}
		return nil
	}
	var via []string
	found := false
	for _, route := range p.Workflow.Routes {
		if route.From == from && route.To == target {
			via = route.Via
			found = true
			break
		}
	}
	// 中断后允许从已到达的中间状态继续；多条不同后续路径时不得猜测。
	if !found {
		for _, route := range p.Workflow.Routes {
			if route.To != target {
				continue
			}
			for i, step := range route.Via {
				if step != from {
					continue
				}
				suffix := route.Via[i+1:]
				if found && strings.Join(via, "\x00") != strings.Join(suffix, "\x00") {
					return fmt.Errorf("requirement %q has ambiguous continuation from %q to %q", id, from, target)
				}
				via = suffix
				found = true
			}
		}
	}
	if !found && from == p.workflowName("planning") && target == p.workflowName("approved") {
		via = []string{p.workflowName("design")}
	}
	path := append(append([]string{}, via...), target)
	for _, next := range path {
		if err := p.setRequirementStatusFrom(ctx, id, next, from); err != nil {
			return fmt.Errorf("requirement %q transition %q → %q failed after reaching %q: %w", id, r.Data.Status.Name, target, from, err)
		}
		from = next
	}
	return nil
}

// SelfCheckRequirement 仅检查指定需求当前可执行的边，不能证明其他状态或工作项的流程。
func (p Provider) SelfCheckRequirement(ctx context.Context, id string) (core.TaskProviderCheck, error) {
	report, err := p.SelfCheck(ctx)
	if err != nil {
		return report, err
	}
	var detail detailResult
	if err = p.Client.Call(ctx, "get_issue_details", map[string]any{"issueID": id}, &detail); err != nil {
		return report, err
	}
	if err = check(detail.Result, detail.Message); err != nil {
		return report, err
	}
	typ, err := p.issueTypeByName(ctx, "需求")
	if err != nil {
		return report, err
	}
	d := detail.Data
	if d.ID != id || d.Project.ID != p.ProjectID || d.IssueType.ID != typ || d.Status.ID == "" || d.Status.Name == "" {
		return report, fmt.Errorf("invalid requirement %q", id)
	}
	targets := map[string]bool{}
	defaultTarget := ""
	switch d.Status.Name {
	case p.workflowName("planning"):
		defaultTarget = p.workflowName("approved")
	case p.workflowName("design"):
		defaultTarget = p.workflowName("approved")
	case p.workflowName("approved"):
		defaultTarget = p.workflowName("development")
	case p.workflowName("development"):
		defaultTarget = p.workflowName("development_done")
	}
	if defaultTarget != "" {
		next := defaultTarget
		if d.Status.Name == p.workflowName("planning") {
			next = p.workflowName("design")
		}
		targets[next] = true
	}
	for _, route := range p.Workflow.Routes {
		if route.From == d.Status.Name {
			next := route.To
			if len(route.Via) > 0 {
				next = route.Via[0]
			}
			targets[next] = true
			if route.To == defaultTarget {
				if route.From == p.workflowName("planning") {
					delete(targets, p.workflowName("design"))
				} else {
					delete(targets, defaultTarget)
				}
				targets[next] = true
			}
		}
	}
	if len(targets) == 0 {
		report.Unverified = append(report.Unverified, fmt.Sprintf("requirement %q current status %q has no configured outgoing check", id, d.Status.Name))
		return report, nil
	}
	var flows struct {
		Result  string `json:"result"`
		Message string `json:"message"`
		Data    []struct {
			ID    string `json:"id"`
			Start string `json:"start"`
			End   string `json:"end"`
		} `json:"data"`
	}
	if err = p.Client.Call(ctx, "get_issue_executable_workflows", map[string]any{"issueID": id}, &flows); err != nil {
		return report, err
	}
	if err = check(flows.Result, flows.Message); err != nil {
		return report, err
	}
	for name := range targets {
		target, err := p.requirementStatusID(ctx, name)
		if err != nil {
			continue
		}
		count := 0
		for _, flow := range flows.Data {
			if flow.ID != "" && flow.Start == d.Status.ID && flow.End == target {
				count++
			}
		}
		if count != 1 {
			report.Issues = append(report.Issues, fmt.Sprintf("requirement %q: %s → %s has %d executable workflows; expected one", id, d.Status.Name, name, count))
		} else {
			report.Checked = append(report.Checked, fmt.Sprintf("requirement %q: %s → %s", id, d.Status.Name, name))
		}
	}
	return report, nil
}
