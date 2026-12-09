package core

import (
	"context"
	"testing"
)

type designStub struct {
	d    Design
	task *taskStub
}

func (d *designStub) GetDesign(context.Context) (Design, error)   { return d.d, nil }
func (d *designStub) PutDesign(_ context.Context, v Design) error { d.d = v; return nil }

func (d *designStub) GetReferences(context.Context, string, string) ([]string, bool, error) {
	return d.task.t.DesignRefs, true, nil
}
func (d *designStub) PutReferences(_ context.Context, _, _ string, refs []string) error {
	d.task.t.DesignRefs = refs
	return nil
}

type taskStub struct{ t Task }

func (*taskStub) Hierarchy() TaskHierarchy { return TaskHierarchy{Known: true} }

func (*taskStub) SelfCheck(context.Context) (TaskProviderCheck, error) {
	return TaskProviderCheck{}, nil
}

func (s *taskStub) List(context.Context) ([]Task, error)           { return []Task{s.t}, nil }
func (s *taskStub) Get(context.Context, string) (Task, error)      { return s.t, nil }
func (s *taskStub) Create(_ context.Context, t Task) (Task, error) { s.t = t; return t, nil }
func (s *taskStub) SetDesignRefs(_ context.Context, _ string, _ string, r []string) (Task, error) {
	s.t.DesignRefs = r
	return s.t, nil
}

func (s *taskStub) UpdateStatus(_ context.Context, t Transition) (Task, error) {
	return Task{ID: t.TaskID, Status: t.To}, nil
}

type taskDataStub struct{ task *taskStub }

func (s taskDataStub) PutTaskData(_ context.Context, _, _ string, t Task) error {
	s.task.t = t
	return nil
}
func (s taskDataStub) GetTaskData(_ context.Context, _, _, _ string) (Task, error) {
	return s.task.t, nil
}
func (s taskDataStub) ListTaskData(_ context.Context, _, _ string) ([]Task, error) {
	return []Task{s.task.t}, nil
}
func TestContextAndReferences(t *testing.T) {
	c := context.Background()
	ts := &taskStub{t: Task{ID: "1", DesignRefs: []string{"api"}}}
	s := Service{Tasks: ts, Storage: &designStub{d: Design{Overview: "overview", Sections: map[string]string{"api": "details"}}, task: ts}, TaskNamespace: "test", IterationID: "i", TaskData: taskDataStub{task: ts}}
	v, e := s.Context(c, "1")
	if e != nil || v.Overview != "overview" || v.Details["api"] != "details" {
		t.Fatalf("context: %#v %v", v, e)
	}
	if _, e = s.SetRefs(c, "1", "1", []string{"missing"}, "", 0); e == nil {
		t.Fatal("missing section accepted")
	}
	ts.t.DesignRefs = []string{"missing"}
	if _, e = s.Context(c, "1"); e == nil {
		t.Fatal("missing section ignored")
	}
}
