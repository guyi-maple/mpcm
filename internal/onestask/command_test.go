package onestask

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"mpcm/internal/output"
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
	case "get_issue_status":
		v = map[string]any{"result": "SUCCESS", "data": []map[string]string{{"uuid": "status1", "name": "待办"}}}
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
	if f.args[1]["projectID"] != "p1" || !strings.Contains(out.String(), "id: a") || !strings.Contains(out.String(), "id: b") {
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

type sprintClient struct {
	calls   int
	args    map[string]any
	failure bool
}

func (f *sprintClient) Call(_ context.Context, name string, args any, out any) error {
	if name != "search_for_sprints" {
		return fmt.Errorf("unexpected tool: %s", name)
	}
	f.calls++
	f.args = args.(map[string]any)
	var data any = map[string]any{"result": "SUCCESS", "data": map[string]any{"list": []map[string]string{{"id": "s1", "name": "Sprint One"}}}}
	if f.failure {
		data = map[string]any{"result": "FAILURE", "message": "permission denied"}
	}
	b, err := json.Marshal(data)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, out)
}
func TestIterationCommands(t *testing.T) {
	cases := []struct {
		args          []string
		project, name string
		wantErr       bool
	}{
		{[]string{"iteration", "list"}, "p1", "", false},
		{[]string{"iteration", "list", "--project", "p2"}, "p2", "", false},
		{[]string{"iteration", "search", "--name", "Sprint"}, "p1", "Sprint", false},
		{[]string{"iteration", "search", "--name", "One", "--project", "p2"}, "p2", "One", false},
		{[]string{"iteration", "search"}, "", "", true},
		{[]string{"iteration", "search", "--name", "  "}, "", "", true},
		{[]string{"iteration", "list", "extra"}, "", "", true},
		{[]string{"iteration", "list", "--name", "x"}, "", "", true},
		{[]string{"iteration", "unknown"}, "", "", true},
	}
	for _, tc := range cases {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			f := &sprintClient{}
			var out bytes.Buffer
			err := command(context.Background(), tc.args, map[string]string{"project": "p1"}, &out, f)
			if (err != nil) != tc.wantErr {
				t.Fatalf("err=%v output=%s", err, out.String())
			}
			if tc.wantErr {
				if f.calls != 0 {
					t.Fatal("invalid command called service")
				}
				return
			}
			if f.calls != 1 || f.args["projectID"] != tc.project {
				t.Fatalf("%+v", f)
			}
			if tc.name == "" {
				if _, ok := f.args["input"]; ok {
					t.Fatal("unexpected search filter")
				}
			} else if f.args["input"] != tc.name {
				t.Fatalf("%+v", f.args)
			}
			if !strings.Contains(out.String(), "s1") || !strings.Contains(out.String(), "NAME") {
				t.Fatal(out.String())
			}
		})
	}
	f := &sprintClient{failure: true}
	err := command(context.Background(), []string{"iteration", "list"}, map[string]string{"project": "p1"}, &bytes.Buffer{}, f)
	if err == nil || !strings.Contains(err.Error(), "permission denied") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestIterationJSONOptIn(t *testing.T) {
	f := &sprintClient{}
	var out bytes.Buffer
	err := command(context.Background(), []string{"iteration", "list", "--formt-json"}, map[string]string{"project": "p1"}, &out, f)
	if err != nil {
		t.Fatal(err)
	}
	var result map[string]any
	if err = json.Unmarshal(out.Bytes(), &result); err != nil {
		t.Fatalf("not JSON: %s %v", out.String(), err)
	}
}

func TestProviderCommandsOutputFormats(t *testing.T) {
	cases := [][]string{{"info"}, {"status", "mappings"}, {"project", "search", "--name", "MPCM"}, {"issue-type", "list"}, {"iteration", "list"}, {"iteration", "search", "--name", "Sprint"}}
	for _, args := range cases {
		for _, jsonMode := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/%v", strings.Join(args, "/"), jsonMode), func(t *testing.T) {
				var out bytes.Buffer
				var client Client = &commandClient{}
				if args[0] == "iteration" {
					client = &sprintClient{}
				}
				ctx := output.WithJSON(context.Background(), jsonMode)
				err := command(ctx, args, map[string]string{"project": "p1", "issue_type": "type", "url": "url"}, &out, client)
				if err != nil {
					t.Fatal(err)
				}
				if json.Valid(out.Bytes()) != jsonMode {
					t.Fatalf("mode=%v output=%s", jsonMode, out.String())
				}
			})
		}
	}
}
func TestProviderJSONRetainsLargeNumber(t *testing.T) {
	raw := json.RawMessage(`{"result":"SUCCESS","version":1796385240228001}`)
	for _, mode := range []bool{false, true} {
		var out bytes.Buffer
		if err := writeResult(&out, raw, mode); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out.String(), "1796385240228001") {
			t.Fatal(out.String())
		}
	}
}
