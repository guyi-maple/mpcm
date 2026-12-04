package core

import (
	"context"
	"errors"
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

func (s *taskStub) UpdateStatus(_ context.Context, tx Transaction, t Transition) (Task, error) {
	return Task{ID: t.TaskID, Status: t.To}, nil
}

type atomicStub struct{ called, committed, rolledBack bool }

func (a *atomicStub) Begin(context.Context, string) (Transaction, error) {
	a.called = true
	return a, nil
}
func (a *atomicStub) Commit(context.Context) error   { a.committed = true; return nil }
func (a *atomicStub) Rollback(context.Context) error { a.rolledBack = true; return nil }
func TestContextAndReferences(t *testing.T) {
	c := context.Background()
	ts := &taskStub{t: Task{ID: "1", DesignRefs: []string{"api"}}}
	s := Service{Tasks: ts, Designs: &designStub{d: Design{Overview: "overview", Sections: map[string]string{"api": "details"}}}}
	v, e := s.Context(c, "1")
	if e != nil || v.Overview != "overview" || v.Details["api"] != "details" {
		t.Fatalf("context: %#v %v", v, e)
	}
	if _, e = s.SetRefs(c, "1", "1", []string{"missing"}); e == nil {
		t.Fatal("missing section accepted")
	}
	ts.t.DesignRefs = []string{"missing"}
	if _, e = s.Context(c, "1"); e == nil {
		t.Fatal("missing section ignored")
	}
}
func TestTransitionDelegatesOnlyValidRequests(t *testing.T) {
	a := &atomicStub{}
	s := Service{Atomic: a, Tasks: &taskStub{}}
	if _, e := s.Transition(context.Background(), Transition{TaskID: "1"}); e == nil || a.called {
		t.Fatal("invalid transition delegated")
	}
	_, e := s.Transition(context.Background(), Transition{TaskID: "1", ExpectedVersion: "1", Actor: "agent", From: "ready", To: "doing"})
	if e != nil || !a.called || !a.committed {
		t.Fatal("valid transition not delegated")
	}
	_, e = (Service{}).List(context.Background())
	if !errors.Is(e, ErrNotConfigured) {
		t.Fatal(e)
	}
}

type failingTasks struct{ taskStub }

func (*failingTasks) UpdateStatus(context.Context, Transaction, Transition) (Task, error) {
	return Task{}, errors.New("update failed")
}
func TestTransitionRollsBackOnUpdateFailure(t *testing.T) {
	a := &atomicStub{}
	s := Service{Tasks: &failingTasks{}, Atomic: a}
	_, err := s.Transition(context.Background(), Transition{TaskID: "1", ExpectedVersion: "1", Actor: "agent", From: "todo", To: "doing"})
	if err == nil || !a.called || !a.rolledBack || a.committed {
		t.Fatalf("unexpected result: %v, %#v", err, a)
	}
}
