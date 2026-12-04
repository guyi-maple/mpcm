package onestask

import (
	"context"
	"encoding/json"
	"errors"
	"mpcm/internal/core"
	"testing"
)

type fakeClient struct {
	calls   []string
	version string
	status  string
	mutate  bool
}

func (f *fakeClient) Call(_ context.Context, name string, _ any, out any) error {
	f.calls = append(f.calls, name)
	var data any
	switch name {
	case "get_issue_details":
		data = map[string]any{"result": "SUCCESS", "data": map[string]any{"id": "id", "title": "task", "status": map[string]string{"id": f.status, "name": f.status}, "serverUpdateStamp": json.Number(f.version)}}
	case "get_issue_executable_workflows":
		data = map[string]any{"result": "SUCCESS", "data": []map[string]string{{"id": "workflow", "start": "todo", "end": "doing"}}}
		if f.mutate {
			f.version = "2"
		}
	case "execute_issue_workflow":
		f.status = "doing"
		f.version = "3"
		data = map[string]string{"result": "SUCCESS"}
	default:
		return errors.New("unexpected tool")
	}
	b, err := json.Marshal(data)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, out)
}
func TestTransitionChecksVersionAgainBeforeWrite(t *testing.T) {
	f := &fakeClient{version: "1", status: "todo", mutate: true}
	p := Provider{Client: f}
	_, err := p.UpdateStatus(context.Background(), core.Transition{TaskID: "id", ExpectedVersion: "1", From: "todo", To: "doing"})
	if err == nil {
		t.Fatal("stale version accepted")
	}
	for _, c := range f.calls {
		if c == "execute_issue_workflow" {
			t.Fatal("stale transition was executed")
		}
	}
}
func TestTransitionSelectsWorkflow(t *testing.T) {
	f := &fakeClient{version: "1", status: "todo"}
	p := Provider{Client: f}
	got, err := p.UpdateStatus(context.Background(), core.Transition{TaskID: "id", ExpectedVersion: "1", From: "todo", To: "doing"})
	if err != nil || got.Status != "doing" || got.Version != "3" {
		t.Fatalf("%+v %v", got, err)
	}
}

func TestArchiveTasksChecksCompletion(t *testing.T) {
	f := &fakeClient{version: "1", status: "doing"}
	p := Provider{Client: f}
	if err := p.ArchiveTasks(context.Background(), "iteration", []string{"id"}); err == nil {
		t.Fatal("unfinished task accepted")
	}
	f.status = "已关闭"
	if err := p.ArchiveTasks(context.Background(), "iteration", []string{"id"}); err != nil {
		t.Fatal(err)
	}
}
