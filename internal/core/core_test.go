package core

import (
	"context"
	"testing"
)

type designStub struct{ d Design }

func (d *designStub) Get(context.Context) (Design, error)   { return d.d, nil }
func (d *designStub) Put(_ context.Context, v Design) error { d.d = v; return nil }

type taskStub struct{ t Task }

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
func TestContextAndReferences(t *testing.T) {
	c := context.Background()
	ts := &taskStub{t: Task{ID: "1", DesignRefs: []string{"api"}}}
	s := Service{Tasks: ts, Designs: &designStub{d: Design{Overview: "overview", Sections: map[string]string{"api": "details"}}}}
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
