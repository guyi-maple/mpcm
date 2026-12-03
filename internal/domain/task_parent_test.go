package domain

import "testing"

func TestTaskParentValidation(t *testing.T) {
	prefix := "schemaVersion: 1\niterationId: core\ntasks:\n"
	task := func(id, parent string) string {
		return "  - id: " + id + "\n    title: task\n    description: body\n    parentId: '" + parent + "'\n    designRefs: []\n    acceptanceCriteria: []\n"
	}
	for _, tc := range []struct {
		name, input string
		valid       bool
	}{
		{"two levels", task("A", "") + task("B", "A"), true},
		{"self parent", task("A", "A"), false},
		{"three levels", task("A", "") + task("B", "A") + task("C", "B"), true},
		{"cycle", task("A", "B") + task("B", "A"), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseTasks([]byte(prefix + tc.input))
			if (err == nil) != tc.valid {
				t.Fatalf("ParseTasks error = %v", err)
			}
		})
	}
}
