package onestask

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type connectFake struct {
	projects   []namedID
	pages      map[string][]namedID
	next       map[string]string
	calls      []string
	fieldError bool
}

func (f *connectFake) Call(_ context.Context, name string, args any, out any) error {
	f.calls = append(f.calls, name)
	params := args.(map[string]any)
	var payload any
	switch name {
	case "search_for_projects":
		list := []map[string]string{}
		for _, p := range f.projects {
			list = append(list, map[string]string{"id": p.ID, "name": p.Name})
		}
		payload = map[string]any{"result": "SUCCESS", "data": map[string]any{"list": list}}
	case "get_issue_types":
		cursor, _ := params["cursor"].(string)
		list := []map[string]string{}
		for _, p := range f.pages[cursor] {
			list = append(list, map[string]string{"id": p.ID, "name": p.Name})
		}
		next := f.next[cursor]
		payload = map[string]any{"issueTypes": list, "pageInfo": map[string]any{"hasNextPage": next != "", "endCursor": next}}
	case "get_issue_fields":
		if f.fieldError {
			return fmt.Errorf("field failure")
		}
		payload = map[string]string{"result": "SUCCESS"}
	default:
		return fmt.Errorf("unexpected call %s", name)
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, out)
}
func TestConnectByNameAndID(t *testing.T) {
	token := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(token, []byte("token"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name      string
		selectors []string
		wantCalls string
	}{
		{"names", []string{"--project-name", "MPCM", "--issue-type-name", "子任务"}, "search_for_projects,get_issue_types,get_issue_types,get_issue_fields"},
		{"ids", []string{"--project", "p1", "--issue-type", "t2"}, "get_issue_types,get_issue_types,get_issue_fields"},
		{"mixed", []string{"--project-name", "MPCM", "--issue-type", "t2"}, "search_for_projects,get_issue_types,get_issue_types,get_issue_fields"},
		{"mixed-reverse", []string{"--project", "p1", "--issue-type-name", "子任务"}, "get_issue_types,get_issue_types,get_issue_fields"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := &connectFake{projects: []namedID{{"p1", "MPCM"}, {"p2", "MPCM other"}}, pages: map[string][]namedID{"": {{"t1", "缺陷"}}, "1": {{"t2", "子任务"}}}, next: map[string]string{"": "0"}}
			args := append(append([]string{}, tc.selectors...), "--token-file", token)
			settings, err := connect(context.Background(), args, strings.NewReader(""), &bytes.Buffer{}, func(_, _ string) Client { return fake })
			if err != nil {
				t.Fatal(err)
			}
			if settings["project"] != "p1" || settings["issue_type"] != "t2" {
				t.Fatalf("unexpected settings: %v", settings)
			}
			if strings.Join(fake.calls, ",") != tc.wantCalls {
				t.Fatalf("calls %v", fake.calls)
			}
		})
	}
}
func TestConnectRejectsAmbiguousAndInvalidSelectors(t *testing.T) {
	token := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(token, []byte("token"), 0600); err != nil {
		t.Fatal(err)
	}
	mk := func() *connectFake {
		return &connectFake{projects: []namedID{{"p1", "MPCM"}}, pages: map[string][]namedID{"": {{"t1", "子任务"}}}, next: map[string]string{}}
	}
	cases := []struct {
		name     string
		args     []string
		setup    func(*connectFake)
		contains []string
	}{
		{"duplicate project", []string{"--project-name", "MPCM", "--issue-type-name", "子任务"}, func(f *connectFake) { f.projects = append(f.projects, namedID{"p2", "MPCM"}) }, []string{"--project", "p1", "p2"}},
		{"duplicate type across pages", []string{"--project", "p1", "--issue-type-name", "子任务"}, func(f *connectFake) { f.pages["1"] = []namedID{{"t2", "子任务"}}; f.next[""] = "0" }, []string{"--issue-type", "t1", "t2"}},
		{"missing project", []string{"--project-name", "missing", "--issue-type", "t1"}, nil, []string{"not found"}},
		{"missing type", []string{"--project", "p1", "--issue-type-name", "other"}, nil, []string{"supports only"}},
		{"conflicting project", []string{"--project", "p1", "--project-name", "MPCM", "--issue-type", "t1"}, nil, []string{"exactly one"}},
		{"conflicting type", []string{"--project", "p1", "--issue-type", "t1", "--issue-type-name", "子任务"}, nil, []string{"exactly one"}},
		{"truncated projects", []string{"--project-name", "MPCM", "--issue-type", "t1"}, func(f *connectFake) {
			for i := 0; i < 49; i++ {
				f.projects = append(f.projects, namedID{fmt.Sprint(i), "other"})
			}
		}, []string{"truncated", "--project"}},
		{"invalid cursor", []string{"--project", "p1", "--issue-type-name", "子任务"}, func(f *connectFake) { f.next[""] = "0"; f.next["1"] = "0" }, []string{"cursor"}},
		{"failed field validation", []string{"--project", "p1", "--issue-type", "t1"}, func(f *connectFake) { f.fieldError = true }, []string{"field failure"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fake := mk()
			if tc.setup != nil {
				tc.setup(fake)
			}
			args := append(append([]string{}, tc.args...), "--token-file", token)
			settings, err := connect(context.Background(), args, strings.NewReader(""), &bytes.Buffer{}, func(_, _ string) Client { return fake })
			if err == nil || settings != nil {
				t.Fatalf("accepted: %v %v", settings, err)
			}
			for _, s := range tc.contains {
				if !strings.Contains(err.Error(), s) {
					t.Errorf("missing %q: %v", s, err)
				}
			}
		})
	}
}
