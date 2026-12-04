package onestask

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
)

type ancestorClient struct {
	cycle             bool
	requirementStatus string
}

func (f ancestorClient) Call(_ context.Context, name string, args any, out any) error {
	var v any
	switch name {
	case "get_issue_types":
		v = map[string]any{"issueTypes": []map[string]string{{"id": "reqtype", "name": "需求"}}}
	case "get_issue_details":
		id := args.(map[string]any)["issueID"].(string)
		parent := ""
		typ := "subtype"
		status := "todo"
		statusName := "待办"
		category := "to_do"
		switch id {
		case "leaf":
			parent = "parent"
		case "parent":
			parent = "req"
			if f.cycle {
				parent = "leaf"
			}
		case "req":
			typ = "reqtype"
			status = "approved"
			statusName = f.requirementStatus
			category = "in_progress"
		default:
			return fmt.Errorf("unexpected id %s", id)
		}
		v = map[string]any{"result": "SUCCESS", "data": map[string]any{"id": id, "project": map[string]string{"id": "project"}, "issueType": map[string]string{"id": typ}, "parent": map[string]string{"id": parent}, "status": map[string]string{"id": status, "name": statusName, "category": category}, "serverUpdateStamp": 1}}
	default:
		return fmt.Errorf("unexpected %s", name)
	}
	b, _ := json.Marshal(v)
	return json.Unmarshal(b, out)
}
func TestClaimResolvesNestedRequirementAndRejectsCycles(t *testing.T) {
	for _, tc := range []struct {
		name   string
		client ancestorClient
		ok     bool
	}{{"approved", ancestorClient{requirementStatus: "方案评审通过"}, true}, {"development", ancestorClient{requirementStatus: "研发中"}, true}, {"unapproved", ancestorClient{requirementStatus: "方案设计中"}, false}, {"cycle", ancestorClient{cycle: true}, false}} {
		t.Run(tc.name, func(t *testing.T) {
			p := Provider{Client: tc.client, ProjectID: "project", IssueTypeID: "subtype"}
			id, err := p.CheckClaimRequirement(context.Background(), "leaf")
			if (err == nil) != tc.ok || (tc.ok && id != "req") {
				t.Fatalf("id=%q err=%v", id, err)
			}
		})
	}
}
