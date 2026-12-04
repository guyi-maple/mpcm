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
		v = map[string]any{"issueTypes": []map[string]string{{"id": "reqtype", "name": "需求"}}}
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
