package ones

import "testing"

func TestStatusMapping(t *testing.T) {
	m := StatusMapping{Pending: []string{"todo", "not-started"}, Running: []string{"doing"}, Completed: []string{"dev-done"}}
	for id, want := range map[string]string{"todo": "pending", "not-started": "pending", "doing": "running", "dev-done": "completed"} {
		got, err := m.Local(id)
		if err != nil || got != want {
			t.Fatalf("%s: %s %v", id, got, err)
		}
	}
	if _, err := m.Local("business-done"); err == nil {
		t.Fatal("unmapped business status accepted")
	}
	m.Running = append(m.Running, "todo")
	if _, err := m.Local("todo"); err == nil {
		t.Fatal("conflicting mapping accepted")
	}
}
