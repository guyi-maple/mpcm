package onestask

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

type statusClient struct {
	status    string
	statuses  []map[string]string
	workflows []map[string]string
	executed  int
	fail      bool
}

func (f *statusClient) Call(_ context.Context, name string, _ any, out any) error {
	var v any
	switch name {
	case "get_issue_details":
		v = map[string]any{"data": map[string]any{"id": "req", "project": map[string]string{"id": "project"}, "issueType": map[string]string{"id": "reqtype"}, "status": map[string]string{"id": f.status}, "serverUpdateStamp": 1}}
	case "get_issue_types":
		v = map[string]any{"issueTypes": []map[string]string{{"id": "reqtype", "name": "需求"}, {"id": "subtype", "name": "子任务"}}}
	case "get_issue_status":
		v = map[string]any{"data": f.statuses}
	case "get_issue_executable_workflows":
		v = map[string]any{"data": f.workflows}
	case "execute_issue_workflow":
		f.executed++
		if f.fail {
			return fmt.Errorf("disconnected")
		}
		f.status = "target"
		v = map[string]any{"result": "SUCCESS"}
	default:
		return fmt.Errorf("unexpected %s", name)
	}
	b, _ := json.Marshal(v)
	return json.Unmarshal(b, out)
}
func TestRequirementTransitionSelection(t *testing.T) {
	for _, tc := range []struct {
		name                string
		statuses, workflows int
		initial             string
		fail                bool
		wantError           bool
		executed            int
	}{
		{"success", 1, 1, "start", false, false, 1}, {"idempotent", 1, 0, "target", false, false, 0},
		{"missing status", 0, 1, "start", false, true, 0}, {"ambiguous status", 2, 1, "start", false, true, 0},
		{"missing workflow", 1, 0, "start", false, true, 0}, {"ambiguous workflow", 1, 2, "start", false, true, 0},
		{"unknown result", 1, 1, "start", true, true, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &statusClient{status: tc.initial, fail: tc.fail}
			for i := 0; i < tc.statuses; i++ {
				f.statuses = append(f.statuses, map[string]string{"uuid": "target", "name": "目标"})
			}
			for i := 0; i < tc.workflows; i++ {
				f.workflows = append(f.workflows, map[string]string{"id": fmt.Sprint(i), "start": "start", "end": "target"})
			}
			err := (Provider{Client: f, ProjectID: "project"}).setRequirementStatus(context.Background(), "req", "目标")
			if (err != nil) != tc.wantError || f.executed != tc.executed {
				t.Fatalf("error %v, executions %d", err, f.executed)
			}
			if tc.fail && !strings.Contains(err.Error(), "result unknown") {
				t.Fatal(err)
			}
		})
	}
}

type carrierFlowClient struct {
	status     string
	failSecond bool
	executed   []string
}

func (f *carrierFlowClient) Call(_ context.Context, name string, args any, out any) error {
	var v any
	switch name {
	case "get_issue_details":
		names := map[string]string{"plan": "待规划", "design": "方案设计中", "approved": "方案评审通过"}
		v = map[string]any{"result": "SUCCESS", "data": map[string]any{"id": "req", "project": map[string]string{"id": "project"}, "issueType": map[string]string{"id": "reqtype"}, "status": map[string]string{"id": f.status, "name": names[f.status]}, "serverUpdateStamp": 1}}
	case "get_issue_types":
		v = map[string]any{"issueTypes": []map[string]string{{"id": "reqtype", "name": "需求"}, {"id": "subtype", "name": "子任务"}}}
	case "get_issue_status":
		v = map[string]any{"data": []map[string]string{{"uuid": "plan", "name": "待规划"}, {"uuid": "design", "name": "方案设计中"}, {"uuid": "approved", "name": "方案评审通过"}, {"uuid": "development", "name": "研发中"}, {"uuid": "development_done", "name": "研发完成"}}}
	case "get_issue_executable_workflows":
		flows := []map[string]string{}
		if f.status == "plan" {
			flows = append(flows, map[string]string{"id": "first", "start": "plan", "end": "design"})
		}
		if f.status == "design" && !f.failSecond {
			flows = append(flows, map[string]string{"id": "second", "start": "design", "end": "approved"})
		}
		v = map[string]any{"data": flows}
	case "execute_issue_workflow":
		id := args.(map[string]any)["id"].(string)
		f.executed = append(f.executed, id)
		if id == "first" {
			f.status = "design"
		} else {
			f.status = "approved"
		}
		v = map[string]any{"result": "SUCCESS"}
	default:
		return fmt.Errorf("unexpected %s", name)
	}
	b, _ := json.Marshal(v)
	return json.Unmarshal(b, out)
}
func TestCarrierApprovalUsesVerifiedIntermediateWorkflow(t *testing.T) {
	for _, fail := range []bool{false, true} {
		f := &carrierFlowClient{status: "plan", failSecond: fail}
		err := (Provider{Client: f, ProjectID: "project"}).transitionRequirement(context.Background(), "req", "方案评审通过")
		if fail {
			if err == nil || f.status != "design" || len(f.executed) != 1 {
				t.Fatalf("partial: %+v %v", f, err)
			}
		} else if err != nil || f.status != "approved" || len(f.executed) != 2 {
			t.Fatalf("complete: %+v %v", f, err)
		}
	}
}
