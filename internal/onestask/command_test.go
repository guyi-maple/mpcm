package onestask

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

type commandClient struct {
	calls []string
	args  []map[string]any
}

func (f *commandClient) Call(_ context.Context, name string, args any, out any) error {
	f.calls = append(f.calls, name)
	m := args.(map[string]any)
	f.args = append(f.args, m)
	var v any
	switch name {
	case "search_for_projects":
		v = map[string]any{"result": "SUCCESS", "data": []map[string]string{{"name": "MPCM"}}}
	case "get_issue_types":
		if m["cursor"] == nil {
			v = map[string]any{"issueTypes": []map[string]string{{"id": "a"}}, "pageInfo": map[string]any{"hasNextPage": true, "endCursor": "49"}}
		} else if m["cursor"] == "50" {
			v = map[string]any{"issueTypes": []map[string]string{{"id": "b"}}, "pageInfo": map[string]any{"hasNextPage": false}}
		} else {
			return fmt.Errorf("bad cursor: %v", m["cursor"])
		}
	default:
		return fmt.Errorf("unexpected tool: %s", name)
	}
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, out)
}
func TestProviderCommands(t *testing.T) {
	f := &commandClient{}
	var out bytes.Buffer
	ctx := context.Background()
	settings := map[string]string{"project": "p1"}
	if err := command(ctx, []string{"project", "search", "--name", "MPCM"}, settings, &out, f); err != nil {
		t.Fatal(err)
	}
	if f.calls[0] != "search_for_projects" || f.args[0]["input"] != "MPCM" || !strings.Contains(out.String(), "MPCM") {
		t.Fatal(out.String())
	}
	out.Reset()
	if err := command(ctx, []string{"issue-type", "list"}, settings, &out, f); err != nil {
		t.Fatal(err)
	}
	if f.args[1]["projectID"] != "p1" || !strings.Contains(out.String(), `"a"`) || !strings.Contains(out.String(), `"b"`) {
		t.Fatal(out.String())
	}
	out.Reset()
	if err := command(ctx, []string{"project", "search", "--help"}, settings, &out, f); err != nil || !strings.Contains(out.String(), "name") {
		t.Fatalf("%v %s", err, out.String())
	}
	if err := command(ctx, []string{"project", "search"}, settings, &out, f); err == nil {
		t.Fatal("missing name accepted")
	}
}
