package onestask

import (
	"bytes"
	"context"
	"encoding/json"
	"mpcm/internal/output"
	"strings"
	"testing"
)

func TestWorkflowCommandsValidateAndRender(t *testing.T) {
	settings := map[string]string{}
	ctx := context.Background()
	run := func(args ...string) error { return workflowCommand(ctx, args, settings, &bytes.Buffer{}) }
	if err := run("set-status", "--step", "design", "--name", "设计准备"); err != nil {
		t.Fatal(err)
	}
	if err := run("set-status", "--step", "development_done", "--name", "开发完毕"); err != nil {
		t.Fatal(err)
	}
	if err := run("set-route", "--from", "待规划", "--to", "方案评审通过", "--via", "设计准备", "--via", "审批中"); err != nil {
		t.Fatal(err)
	}
	cfg, err := ParseWorkflowConfig(settings["workflow_config"])
	if err != nil || cfg.Names["design"] != "设计准备" || cfg.Names["development_done"] != "开发完毕" || len(cfg.Routes) != 1 || len(cfg.Routes[0].Via) != 2 {
		t.Fatalf("%+v %v", cfg, err)
	}
	before := settings["workflow_config"]
	if err = run("set-route", "--from", "a", "--to", "b", "--via", "a"); err == nil || settings["workflow_config"] != before {
		t.Fatal("invalid route accepted or changed settings")
	}
	if err = run("set-status", "--step", "invalid", "--name", "x"); err == nil {
		t.Fatal("invalid step accepted")
	}
	var out bytes.Buffer
	if err = workflowCommand(output.WithJSON(ctx, true), []string{"show"}, settings, &out); err != nil || !json.Valid(out.Bytes()) || !strings.Contains(out.String(), "设计准备") {
		t.Fatalf("%s %v", out.String(), err)
	}
}
func TestSelfCheckReportsMissingAndUnverifiable(t *testing.T) {
	f := &workflowClient{}
	p := Provider{Client: f, ProjectID: "project", IssueTypeID: "subtype"}
	report, err := p.SelfCheck(context.Background())
	if err != nil || len(report.Issues) != 4 || len(report.Unverified) == 0 {
		t.Fatalf("%+v %v", report, err)
	}
}
func TestConfiguredRouteAndNames(t *testing.T) {
	f := &carrierFlowClient{status: "plan"}
	p := Provider{Client: f, ProjectID: "project", Workflow: WorkflowConfig{Names: map[string]string{"planning": "待规划", "design": "方案设计中", "approved": "方案评审通过"}, Routes: []WorkflowRoute{{From: "待规划", To: "方案评审通过", Via: []string{"方案设计中"}}}}}
	if err := p.transitionRequirement(context.Background(), "req", p.workflowName("approved")); err != nil || f.status != "approved" || len(f.executed) != 2 {
		t.Fatalf("%+v %v", f, err)
	}
}

func TestSelfCheckRequirementChecksOnlyCurrentEdge(t *testing.T) {
	for _, tc := range []struct {
		fail    bool
		issues  int
		checked int
	}{{false, 0, 1}, {true, 1, 0}} {
		f := &carrierFlowClient{status: "design", failSecond: tc.fail}
		p := Provider{Client: f, ProjectID: "project", IssueTypeID: "subtype"}
		report, err := p.SelfCheckRequirement(context.Background(), "req")
		if err != nil || len(report.Issues) != tc.issues || len(report.Checked) != tc.checked || len(report.Unverified) == 0 {
			t.Fatalf("%+v %v", report, err)
		}
	}
}
func TestWorkflowRouteResumesAtIntermediate(t *testing.T) {
	f := &carrierFlowClient{status: "design"}
	p := Provider{Client: f, ProjectID: "project", Workflow: WorkflowConfig{Routes: []WorkflowRoute{{From: "待规划", To: "方案评审通过", Via: []string{"方案设计中"}}}}}
	if err := p.transitionRequirement(context.Background(), "req", p.workflowName("approved")); err != nil || f.status != "approved" || len(f.executed) != 1 {
		t.Fatalf("%+v %v", f, err)
	}
}

// 重命名状态不改变工作流 ID，覆盖名称映射接入执行路径。
type renamedCarrierClient struct{ inner carrierFlowClient }

func (f *renamedCarrierClient) Call(ctx context.Context, name string, args any, out any) error {
	var raw json.RawMessage
	if err := f.inner.Call(ctx, name, args, &raw); err != nil {
		return err
	}
	data := strings.NewReplacer("待规划", "计划", "方案设计中", "设计准备", "方案评审通过", "评审完成", "研发中", "实施").Replace(string(raw))
	return json.Unmarshal([]byte(data), out)
}
func TestRenamedStatusesAreUsedByCarrierTransition(t *testing.T) {
	f := &renamedCarrierClient{inner: carrierFlowClient{status: "plan"}}
	p := Provider{Client: f, ProjectID: "project", Workflow: WorkflowConfig{Names: map[string]string{"planning": "计划", "design": "设计准备", "approved": "评审完成", "development": "实施"}}}
	if err := p.transitionRequirement(context.Background(), "req", p.workflowName("approved")); err != nil || f.inner.status != "approved" || len(f.inner.executed) != 2 {
		t.Fatalf("%+v %v", f.inner, err)
	}
}

func TestConfigureSubtaskTransition(t *testing.T) {
	settings := map[string]string{}
	var out bytes.Buffer
	if err := workflowCommand(context.Background(), []string{"set-transition", "--state", "doing", "--id", "w-21"}, settings, &out); err != nil {
		t.Fatal(err)
	}
	cfg, err := ParseWorkflowConfig(settings["workflow_config"])
	if err != nil || cfg.Transitions["doing"] != "w-21" {
		t.Fatalf("%+v %v", cfg, err)
	}
	if err = workflowCommand(context.Background(), []string{"set-transition", "--state", "invalid", "--id", "x"}, settings, &out); err == nil {
		t.Fatal("invalid state accepted")
	}
}
